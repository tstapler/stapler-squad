package backlogsvc

// backlog_service_trigger_triage.go — TriggerTriage/CancelTriage, the RPC handlers that
// kick off (and cancel) headless triage for a backlog item, plus the helpers used
// exclusively by them. Split out of backlog_service_triage.go (2026-09-12,
// complexity x churn hotspot — see docs/reference/hotspot-ranking.md): TriggerTriage was
// that file's single most complex function (517 lines, sync RPC-handler setup wrapping
// one large async goroutine body — the same shape session_service.go's StreamTerminal
// had). Pure file-level move, no behavior change.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogkernel"
	"github.com/tstapler/stapler-squad/server/services/backlogsvc/backlogproto"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/pipelinemode"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/stagecfg"
)

// notifyTriagePersistFailure publishes an operator-facing notification when one or more of
// the post-triage persistence steps (saving the triage result, saving the plan artifacts
// path, or transitioning the item to Ready) fails. These failures previously only reached
// the log file — never the operator — so an item could complete triage successfully and
// still sit stuck at 'idea' forever with no signal. No-op if no event bus is wired.
func (s *BacklogService) notifyTriagePersistFailure(ctx context.Context, itemID, itemTitle string, failures []string, statusAdvanced bool) {
	if s.eventBus == nil {
		return
	}
	title := "Triage completed but a save step failed"
	body := fmt.Sprintf("%s — triage ran successfully, but failed: %s.", itemTitle, strings.Join(failures, "; "))
	if !statusAdvanced {
		body += " The item is still at 'idea' — retry manually or re-trigger triage."
	}
	// itemID as sessionID — see comment in notifyReworkCapHit above.
	s.eventBus.Publish(events.NewNotificationEvent(
		itemID, "", uuid.New().String(),
		int32(sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING),
		notify.DerivePriority(true, true), // urgent, important — a silent save failure that leaves the item stuck
		title, body,
		map[string]string{"item_id": itemID},
	))
}

// sanitizeTriageTitle turns an LLM-supplied HeadlessTriageResult.Title into a
// value safe to use as a filepath.Join path segment, a commit message
// fragment, and branch-name input. ParseHeadlessTriageResult
// (session/backlog_triage.go) unmarshals Title straight from the triage LLM's
// JSON output and never sanitizes it — used raw, a crafted title such as
// "../../../etc/passwd" resolves outside triageWorkDir when joined into
// PlanArtifactsPath, which readPlanFile (session/backlog_review.go) later
// opens: an arbitrary-file-read primitive if a backlog item's content can
// steer the triage LLM's output (this repo already treats triage-time prompt
// injection as a realistic threat, not hypothetical). Slugify already strips
// everything but lowercase alnum/hyphen, which rules out ".." and any path
// separator, so it doubles as the sanitizer here; callers must use this
// return value (not result.Title) everywhere the title reaches a path,
// commit message, or branch name. Falls back to a short itemID-derived slug
// when the title sanitizes away to nothing (empty, or all punctuation/symbols).
func sanitizeTriageTitle(title, itemID string) string {
	if s := backlogkernel.Slugify(title); s != "" {
		return s
	}
	return "item-" + itemID[:min(len(itemID), 8)]
}

// sddPlanArtifactsSubdirs are the project_plans/<name>/ subdirectories SDD
// triage may have written plan.md into, tried in order. "implementation" is
// what sddTriagePromptTemplate (session/pipelinemode/pipeline_mode_seed.go) asks for; the
// empty string (project_plans/<name>/ itself) covers the LLM skipping that
// subdirectory — the next most common drift observed across this repo's own
// project_plans/ history (13 of 257 real plan.md files land flat at the
// project root rather than under implementation/, per a 2026-10-17 sweep —
// see backlog item 1cfae441-8953-41e6-803d-959062119d4f).
var sddPlanArtifactsSubdirs = []string{"implementation", ""}

// resolveSDDPlanArtifactsPath returns the first project_plans/<name>/<subdir>
// directory (sddPlanArtifactsSubdirs order) that actually contains a plan.md
// after an SDD-mode triage run, or the documented "implementation" location
// if none do. This disambiguation needs the stricter plan.md-level check —
// project_plans/<name>/ itself almost always exists (requirements.md etc.
// land there regardless), so a directory-level check on the root candidate
// would trivially "succeed" even when plan.md actually landed in some other
// subdirectory entirely (e.g. decisions/) — but the caller's own persistence
// gate deliberately stays directory-level once a candidate is chosen here
// (see its call site's comment for why). This function never creates a
// directory; returning the "implementation" fallback here is only a label
// for the not-found case, not a claim that it exists.
// kibitzer:ignore primitive-obsession -- two plain path components for a
// private path-join helper; matches sanitizeTriageTitle's identical shape
// immediately above, no behavior hides behind either string here.
func resolveSDDPlanArtifactsPath(triageWorkDir, sanitizedTitle string) string {
	base := filepath.Join(triageWorkDir, "project_plans", sanitizedTitle)
	for _, sub := range sddPlanArtifactsSubdirs {
		candidate := filepath.Join(base, sub)
		if _, err := os.Stat(filepath.Join(candidate, "plan.md")); err == nil {
			return candidate
		}
	}
	return filepath.Join(base, "implementation")
}

// sddPlanSnapshotDirName holds the copied SDD plan inside an item's durable triage dir.
const sddPlanSnapshotDirName = "sdd-plan"

const (
	maxSDDPlanSnapshotFiles = 500
	maxSDDPlanSnapshotBytes = 20 << 20
)

// snapshotSDDPlanOutOfWorktree copies the SDD plan from its triage worktree (removed on
// cleanup) into dst and returns dst. Only regular files are copied: the plan is written by
// an agent, so symlinks are skipped rather than followed out of the tree. A failed copy
// leaves any previous dst intact.
func snapshotSDDPlanOutOfWorktree(src, dst string) (string, error) {
	if fi, err := os.Lstat(src); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("plan source %q is not a real directory (err: %v)", src, err)
	}
	tmp, old := dst+".tmp", dst+".old"
	if err := os.RemoveAll(tmp); err != nil {
		return "", fmt.Errorf("clear temp plan snapshot: %w", err)
	}
	if err := copyRegularFiles(src, tmp); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("copy plan out of worktree: %w", err)
	}
	// Swap via .old so dst is missing only between two renames, and is restored if the second fails.
	_ = os.RemoveAll(old)
	if err := os.Rename(dst, old); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("move previous plan snapshot aside: %w", err)
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Rename(old, dst)
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("install plan snapshot: %w", err)
	}
	_ = os.RemoveAll(old)
	return dst, nil
}

// copyRegularFiles copies directories and regular files from src to dst, skipping symlinks
// and anything else, and fails past the file-count or byte caps.
func copyRegularFiles(src, dst string) error {
	var files int
	var total int64
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case !d.Type().IsRegular():
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if files++; files > maxSDDPlanSnapshotFiles {
			return fmt.Errorf("more than %d files", maxSDDPlanSnapshotFiles)
		}
		if total += info.Size(); total > maxSDDPlanSnapshotBytes {
			return fmt.Errorf("more than %d bytes", maxSDDPlanSnapshotBytes)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

// retitleTriageWorktreeToFinalBranch moves wt's branch from its provisional
// "triage-<item-id>" name onto the exact "backlog/<repo>-<title>" branch
// spawnSessionAfterGates will independently compute and look for once this item
// reaches a real work session (via BacklogWorkBranchSlug — see its doc comment
// for why both sides must share that one function); title comes from
// triageShortTitle, which picks up this exact title from the triage result
// this goroutine is about to persist. So the eventual work session reuses this
// same worktree, and its already-committed planning docs, instead of starting
// fresh from main.
//
// Best-effort: any failure (including the target branch already being checked
// out elsewhere — a stale leftover from an earlier run, most likely) just
// leaves wt on its provisional branch, logged but non-fatal. The committed docs
// are never lost either way, only not picked up automatically —
// spawnSessionAfterGates falls back to creating its own worktree off main, same
// as if this had never run.
func retitleTriageWorktreeToFinalBranch(itemID, repoPath, title string, wt *git.GitWorktree) {
	if title == "" {
		return
	}
	finalBranch := instance.BacklogWorkBranchName(backlogkernel.BacklogWorkBranchSlug(repoPath, title))

	if renameErr := wt.RenameBranch(finalBranch); renameErr != nil {
		log.Warn("[TriggerTriage] failed to rename triage worktree branch", "item", itemID, "branch", finalBranch, "error", renameErr)
	}
}

// cleanupProvisionalTriageWorktree removes a triage worktree that was created
// for this run but never reached the commit+rename step (LLM call failed,
// result parsing failed) — otherwise it's an orphaned triage-<itemID>
// worktree/branch that nothing ever reuses or removes. Once
// retitleTriageWorktreeToFinalBranch has run, the worktree is promoted for
// reuse and must not be cleaned up here.
func cleanupProvisionalTriageWorktree(itemID string, wt *git.GitWorktree) {
	if wt == nil {
		return
	}
	if cleanupErr := wt.Cleanup(); cleanupErr != nil {
		log.Warn("[TriggerTriage] failed to clean up provisional triage worktree", "item", itemID, "error", cleanupErr)
	}
}

// testTriageCompleteHook, when non-nil, is invoked with the item's ID as the
// last thing TriggerTriage's background goroutine does on every exit path.
// Production code never sets this; it exists so tests can wait for the
// goroutine to actually finish instead of polling item status, which flips
// before the goroutine's trailing writes land. Callers must filter by item
// ID themselves — this is one shared hook across all tests, and a leftover
// goroutine from an unmigrated test can still fire it. Modeled on
// backlog_service_events.go's testAfterSubscribeHook.
//
// WARNING: this is one package-level variable shared by the whole test
// binary. Do not add t.Parallel() to a test that sets this hook unless it
// also filters by item ID and tolerates callbacks from concurrently running
// tests — see session_service_test.go's newRateLimitHiddenTestFixture for the
// kind of cross-subtest crosstalk a shared-state test double can cause under
// t.Parallel().
var (
	// testTriageCompleteHookMu guards concurrent read/write of the hook from
	// a test goroutine (setter) and a still-running TriggerTriage goroutine
	// (reader) — required under -race even though a stale read would often
	// be harmless in practice.
	testTriageCompleteHookMu sync.Mutex
	testTriageCompleteHook   func(itemID string)
)

func setTestTriageCompleteHook(hook func(itemID string)) {
	testTriageCompleteHookMu.Lock()
	defer testTriageCompleteHookMu.Unlock()
	testTriageCompleteHook = hook
}

func callTestTriageCompleteHook(itemID string) {
	testTriageCompleteHookMu.Lock()
	hook := testTriageCompleteHook
	testTriageCompleteHookMu.Unlock()
	if hook != nil {
		hook(itemID)
	}
}

// triageResetError maps a failed ready->idea reset to the RPC error. A lost
// compare-and-swap means a work session raced the re-triage; anything else is
// an engine denial, returned to the operator as is.
func triageResetError(itemID string, transErr error) error {
	if errors.Is(transErr, domain.ErrPreconditionFailed) {
		log.Warn("[TriggerTriage] moved past ready before triage reset (race with work-session spawn); aborting re-triage", "item", itemID)
		return connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("item %s was already moved past ready — a work session may have just started; retry after it completes", itemID))
	}
	return connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("cannot reset item %s to idea for re-triage: %w", itemID, transErr))
}

// TriggerTriage kicks off a headless triage planning call for a backlog item.
// Returns immediately after creating an ItemSession; actual triage runs in a goroutine.
// +api: backlog:trigger-triage
//
//nolint:gocognit,gocyclo,funlen // pre-existing complexity relocated verbatim by the backlog_service_triage.go split (sdd:fix-hotspot, 2026-09-12); reducing it is a separate follow-up, not a file move
func (s *BacklogService) TriggerTriage(
	ctx context.Context,
	req *connect.Request[sessionv1.TriggerTriageRequest],
) (*connect.Response[sessionv1.TriggerTriageResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	// 1. Load item.
	item, err := s.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		if ent.IsNotFound(err) || errors.Is(err, domain.ErrNotFound) {
			return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item %q not found", req.Msg.ItemId))
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to get backlog item: %w", err))
	}

	// 2. Status guard — triage is only valid for idea or ready items.
	if item.Status != string(domain.BacklogStatusIdea) && item.Status != string(domain.BacklogStatusReady) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("item must be in %q or %q status to trigger triage, got %q",
				domain.BacklogStatusIdea, domain.BacklogStatusReady, item.Status))
	}

	// 3. Repo path required.
	if item.RepoPath == "" {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("set repo_path before triggering triage"))
	}

	// 3z. repo_path must be an absolute, existing directory. Without this check, a
	// bare slug (e.g. "stapler-squad" instead of
	// "/home/tstapler/Programming/stapler-squad") reaches the headless LLM
	// subprocess's WorkDir unchanged (see the goroutine's CallOptions.WorkDir below),
	// and os/exec has a well-documented quirk: when Cmd.Dir doesn't exist, the
	// fork/exec error names the EXECUTABLE path, not the directory — e.g.
	// "fork/exec /home/tstapler/.local/bin/claude: no such file or directory" — which
	// looks exactly like the claude binary is missing even though the binary is fine
	// and the real problem is the bogus working directory (BUG-062). Validating here,
	// synchronously and before any ItemSession/artifact-dir creation, means every
	// caller (this RPC, MaybeTriggerTriage, and any future creation path that reuses
	// it) gets an immediate, correctly-attributed rejection instead of a doomed
	// goroutine that fails 0-1s later with a misleading error.
	if !filepath.IsAbs(item.RepoPath) {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("repo_path %q is not an absolute path", item.RepoPath))
	}
	if fi, statErr := os.Stat(item.RepoPath); statErr != nil || !fi.IsDir() {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("repo_path %q does not exist or is not a directory", item.RepoPath))
	}

	// 3a. Orphan-aware guard: if an open triage session exists, check whether it is
	// genuinely still running — via s.triageInFlight for a headless call (this
	// process's own in-memory liveness record, see that field's doc comment) or via
	// sessionStopper for a live tmux session — and tombstone it only if it is not.
	existingSessions, listErr := s.storage.ListItemSessions(ctx, req.Msg.ItemId)
	if listErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list triage sessions: %w", listErr))
	}
	if err := s.tombstoneOrphanTriageSessions(ctx, req.Msg.ItemId, item.Status, existingSessions); err != nil {
		return nil, err
	}

	// 3a-i. Atomic check-and-set, closing the TOCTOU window between the check above
	// (which only sees already-persisted session rows) and this item's new
	// ItemSession row being created below: two concurrent TriggerTriage calls for the
	// same item (a manual "Retry now" racing the periodic reconciliation sweep, say)
	// could otherwise both pass the check above before either has written its row.
	// Mirrors spawnInFlight's identical guard on SpawnSessionFromItem above. Cleared
	// via triageStarted below if this call returns before actually launching the
	// goroutine, or via the goroutine's own defer once it does launch.
	if _, alreadyInFlight := s.triageInFlight.LoadOrStore(req.Msg.ItemId, struct{}{}); alreadyInFlight {
		return nil, connect.NewError(connect.CodeAlreadyExists,
			fmt.Errorf("triage session already running for item %s", req.Msg.ItemId))
	}
	triageStarted := false
	defer func() {
		if !triageStarted {
			s.triageInFlight.Delete(req.Msg.ItemId)
		}
	}()

	// 3a-ii. Size gate: an item over the diff budget is split into siblings instead of
	// triaged. Skipped for feedback refines (the item already passed triage) and for
	// siblings of an earlier split. Runs under the in-flight guard so two concurrent
	// triggers cannot both split.
	if req.Msg.Feedback == "" {
		if split, splitErr := s.maybeSplitOversized(ctx, item, existingSessions); splitErr != nil {
			return nil, splitErr
		} else if split {
			return connect.NewResponse(&sessionv1.TriggerTriageResponse{}), nil
		}
	}

	// 3b. If re-triggering on a "ready" item, move it back to "idea".
	// Use a precondition so a concurrent work-session spawn (ready→in_progress) that
	// races with this re-triage doesn't drag the item backwards to idea.
	if item.Status == string(domain.BacklogStatusReady) {
		precondition := &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusReady)}
		if _, transErr := s.storage.GatedTransition(ctx, backlogdto.TransitionRequest{
			Caller: domain.CallerOperatorTriggerTriage, ItemID: req.Msg.ItemId, Observed: item, To: domain.BacklogStatusIdea,
			Precondition: precondition, TriggeredBy: instance.TriggeredByUser,
		}); transErr != nil {
			return nil, triageResetError(req.Msg.ItemId, transErr)
		}
	}

	// 3c. Feedback-driven refine: find the most recent completed triage result to
	// revise. Refining requires one to exist — feedback on an item with no completed
	// triage falls back to a confusing fresh run, so reject explicitly instead.
	feedback := strings.TrimSpace(req.Msg.Feedback)
	priorResult, havePrior := findPriorTriageResult(existingSessions)
	if feedback != "" && !havePrior {
		return nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("no completed triage result to refine for item %s — trigger initial triage first", req.Msg.ItemId))
	}
	nextIteration := priorResult.Iteration + 1

	// 4. Build artifact dir path under ~/.stapler-squad/triage-artifacts/<item-id>/
	//    so triage workers don't write into the item's git repo.
	triageBase, triageBaseErr := s.cfg.TriageArtifactDirOrDefault()
	if triageBaseErr != nil {
		return nil, connect.NewError(connect.CodeInternal,
			fmt.Errorf("failed to resolve triage artifact dir: %w", triageBaseErr))
	}
	artifactAbsPath := filepath.Join(triageBase, item.ID)

	// 5. Create artifact dir.
	if mkErr := os.MkdirAll(artifactAbsPath, 0o750); mkErr != nil {
		return nil, connect.NewError(connect.CodeInternal,
			fmt.Errorf("failed to create artifact dir %s: %w", artifactAbsPath, mkErr))
	}

	// 6. Require headless pool.
	if s.headlessPool == nil {
		return nil, connect.NewError(connect.CodeUnimplemented,
			fmt.Errorf("headless pool not available — ensure claude binary is installed"))
	}

	// 7. Build triage prompt — a fresh triage, or a feedback-driven refine of the
	// most recent completed result. The retriage (feedback != "") branch deliberately
	// stays on BuildHeadlessRetriagePrompt directly and is NOT routed through
	// PipelineEngine — "refine the existing plan" is mode-independent
	// (research/architecture.md §3). Only the first-triage branch is routed through
	// the engine (Epic 1.5, Story 1.5.3).
	var triagePrompt string
	if feedback != "" {
		if req.Msg.ChatMode {
			triagePrompt = pipeline.BuildHeadlessChatRetriagePrompt(item, artifactAbsPath, priorResult, feedback)
		} else {
			triagePrompt = pipeline.BuildHeadlessRetriagePrompt(item, artifactAbsPath, priorResult, feedback)
		}
	} else {
		triagePrompt = s.triagePromptFor(item, artifactAbsPath)
	}

	log.Info("[PipelineEngine] stage=triage", "item", item.ID, "mode", backlogdto.ResolvedModeLabel(item.PipelineMode))

	// 8. Create ItemSession synchronously before goroutine (prevents TOCTOU on orphan guard).
	// Snapshot the resolved PipelineMode slug + content hash — see the comment on the
	// equivalent SpawnSessionFromItem call site above for the nil-guard rationale.
	triageSessionUUID := domain.HeadlessTriageUUIDPrefix + uuid.New().String()
	var triagePipelineModeSnapshotHash string
	if s.pipelineEngine != nil {
		triagePipelineModeSnapshotHash, _ = s.pipelineEngine.ContentHashFor(backlogdto.PipelineMode(item.PipelineMode))
	}

	// Resolve this stage's configured (program, model) executor before creating
	// the ItemSession row, so the row's snapshot fields reflect exactly what
	// will run. ComputeExecutorHash is deliberately computed from the RAW
	// triageExecModel (e.g. "family:opus"), never the ResolveModel-resolved
	// concrete ID below — see ComputeExecutorHash's doc comment for why hashing
	// the resolved value would permanently false-flag drift against the
	// mode-side hash (Task 5.2.4a).
	var triageExecProgram, triageExecModel string
	if s.pipelineEngine != nil {
		triageExecProgram, triageExecModel = s.pipelineEngine.ExecutorFor(item, stagecfg.StageRoleTriage)
	}
	triageExecutorHash := pipeline.ComputeExecutorHash(triageExecProgram, triageExecModel)
	triageCaller, triageConfiguredProgram, triageFallbackReason := s.resolveHeadlessCaller(triageExecProgram, item.ID, "triage")
	triageResolvedModel := resolveTriageModel(s.cfg, s.modelFamilies, triageExecProgram, triageExecModel)

	is, err := s.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:                   item.ID,
		SessionUUID:              triageSessionUUID,
		SessionRole:              instance.SessionRoleTriage,
		AcSnapshot:               item.AcceptanceCriteria,
		PipelineModeSnapshot:     item.PipelineMode,
		PipelineModeSnapshotHash: triagePipelineModeSnapshotHash,
		ResolvedProgram:          triageExecProgram,
		ResolvedModel:            triageResolvedModel,
		ExecutorSnapshotHash:     triageExecutorHash,
		ConfiguredProgram:        triageConfiguredProgram,
		ExecutorFallbackReason:   triageFallbackReason,
	})
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to create triage item session: %w", err))
	}

	log.Info("[TriggerTriage] headless triage started", "item", item.ID, "session", triageSessionUUID, "path", artifactAbsPath)

	// 9. Drive triage asynchronously so the RPC returns immediately.
	itemID := item.ID
	itemRepoPath := item.RepoPath
	isID := is.ID
	iteration := nextIteration
	triageStarted = true
	go func() {
		// Registered first so it runs last (defers are LIFO) — fires only after
		// every other defer in this goroutine (semaphore release, cancel) has
		// run, on every exit path. See testTriageCompleteHook's doc comment.
		defer callTestTriageCompleteHook(itemID)

		// Clears the triageInFlight entry set at 3a-i above no matter how this
		// goroutine exits, so the item is never left permanently un-retriggerable.
		defer s.triageInFlight.Delete(itemID)

		// Acquire concurrency semaphore (cfg.MaxConcurrentTriageOrDefault; excess runs queue here).
		select {
		case s.triageSem <- struct{}{}:
		case <-s.shutdownCtx.Done():
			// cleanupCtx is a separate context for DB writes that must complete even
			// after shutdownCtx is cancelled. Passing shutdownCtx here would cause the
			// write to fail immediately with context.Canceled.
			cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cleanupCancel()
			// EndReason="shutdown" (not the plain UpdateItemSessionEnded) — BUG-065.
			// This item never even reached the semaphore (8 concurrent slots, see
			// triageSem above); it was still queued when our own graceful shutdown
			// fired. reconcileOrphanedTriageItems' shutdown carve-out (session/backlog_lifecycle.go)
			// only recognizes EndReason=="shutdown" to respawn for free with no
			// stuck-notification; leaving this blank made every queued-but-never-started
			// item indistinguishable from a genuine unclassified triage failure.
			_ = s.storage.UpdateItemSessionEndedWithReason(cleanupCtx, isID, time.Now(), "shutdown")
			return
		}
		defer func() { <-s.triageSem }()

		// Shape A (session.LivenessKindDurationBudget), keyed session.BacklogStatusIdea —
		// the same key reconcileOrphanedTriageItems' staleness gate resolves against
		// (session/backlog_lifecycle_triage.go), so ExpectedDuration and StalenessThreshold
		// can never independently drift apart for the same item (BUG-055's actual
		// invariant — Epic 1.4, Story 1.4.2). BacklogStatusIdea is used rather than
		// item.Status directly: by this point item.Status may still hold its pre-3b-transition
		// value ("ready") in this closure's captured struct even though the item's real status
		// is idea for the duration of this call — an unresolved "ready" key would fall through
		// to NoTimeoutLiveness (0 ExpectedDuration), an immediate-timeout regression. Nil-guarded:
		// an unwired/unresolvable engine falls back to the literal TriageCallBudget constant,
		// byte-for-byte unchanged from before.
		callBudget := backlogkernel.TriageCallBudget
		if livenessEngine := s.LivenessEngine(); livenessEngine != nil {
			if def, defErr := livenessEngine.LivenessFor(domain.BacklogStatusIdea, backlogdto.PipelineMode(item.PipelineMode)); defErr == nil && !def.IsNoTimeout() {
				callBudget = def.ExpectedDuration
			}
		}
		triageCtx, cancel := context.WithTimeout(s.shutdownCtx, callBudget)
		defer cancel()

		// Run triage in a dedicated worktree, not itemRepoPath directly. SDD-mode
		// triage prompts (session/pipelinemode/pipeline_mode_seed.go's sddTriagePromptTemplate)
		// deliberately write project_plans/<name>/ relative to CWD rather than to
		// artifactAbsPath above — by design, so those docs land in the target repo
		// and travel with the eventual PR (see that file's design-rationale
		// comment). But itemRepoPath is routinely a shared or actively-used
		// checkout (an app-managed mirror other sessions touch, or — for items
		// created interactively with repo_path defaulted to the calling session's
		// own cwd — a developer's live working directory), so writing uncommitted
		// planning docs directly into it pollutes whatever else is happening
		// there. A worktree gives the research phase the same real repo content
		// (git worktrees share history/objects with the main checkout) while
		// isolating the writes; falls back to itemRepoPath directly if worktree
		// creation fails (e.g. itemRepoPath isn't a git repo at all — some items
		// legitimately target a plain directory).
		triageWorkDir := itemRepoPath
		var triageWorktree *git.GitWorktree
		// Anchor to the main repo root and branch from its default branch tip,
		// exactly like session.CreateBacklogWorktree does for the real work
		// session — not from itemRepoPath's ambient HEAD. Without this, an item
		// filed by an agent that passed its own in-progress worktree as repo_path
		// forked triage (and, via retitleTriageWorktreeToFinalBranch below, the
		// item's eventual work branch too) from that agent's feature branch
		// instead of main. item.BaseBranch is the deliberate opt-out of that
		// default: when set, triage forks from that named branch instead (still
		// origin-first, falling back to local). Best-effort at every step: any
		// resolution failure falls back to the pre-fix behavior (branch from
		// ambient HEAD), and any worktree-creation failure falls back to running
		// triage directly in itemRepoPath, both unchanged from before — a bad
		// BaseBranch is still caught loudly later, when the real work session is
		// spawned via CreateBacklogWorktree, which hard-errors instead.
		triageRepoRoot, mainRepoErr := repopath.ResolveMainRepoRoot(itemRepoPath)
		if mainRepoErr != nil {
			triageRepoRoot = itemRepoPath
		}
		triageBranchName := config.LoadConfig().BranchPrefix + git.SanitizeBranchName("triage-"+itemID)
		var triageBaseSHA string
		var baseErr error
		if item.BaseBranch != "" {
			triageBaseSHA, baseErr = git.ResolveExplicitBranchSHA(triageRepoRoot, item.BaseBranch)
		} else {
			_, triageBaseSHA, baseErr = git.ResolveWorktreeBaseCommit(triageRepoRoot)
		}
		var wt *git.GitWorktree
		var wtErr error
		if baseErr == nil && triageBaseSHA != "" {
			wt, _, wtErr = git.NewGitWorktreeFromCommitSHA(triageRepoRoot, "triage-"+itemID, triageBranchName, triageBaseSHA)
		} else {
			wt, _, wtErr = git.NewGitWorktree(triageRepoRoot, "triage-"+itemID)
		}
		if wtErr != nil {
			log.Warn("[TriggerTriage] failed to create isolated worktree, running triage directly in repo_path", "item", itemID, "error", wtErr)
		} else if setupErr := wt.Setup(); setupErr != nil {
			log.Warn("[TriggerTriage] failed to set up isolated worktree, running triage directly in repo_path", "item", itemID, "error", setupErr)
		} else {
			triageWorktree = wt
			triageWorkDir = wt.GetWorktreePath()
		}

		callStart := time.Now()
		var triageCostUSD float64
		// triageCostPriced defaults true (not Go's zero value) so a call that fails
		// before the sink ever fires (e.g. subprocess launch failure) reads as "no
		// cost incurred," matching cost_priced's own schema default, rather than as
		// an untrustworthy $0 that would otherwise trip the persistence guard below.
		triageCostPriced := true
		var triageConversationID string
		raw, callErr := triageCaller.CallBlocking(triageCtx,
			headless.FeatureKeyTriage,
			headless.HeadlessTriageSystemPrompt(),
			triagePrompt,
			// WorkDir-only, no PermissionMode — matches the empirically-verified
			// precedent from ADR-001 (project_plans/backlog-already-implemented),
			// re-confirmed live against the real CLI: a WorkDir-bearing claude -p
			// call with no --permission-mode flag grants real Write/Bash access via
			// Claude Code's own auto-mode default (defaultMode: "auto" in
			// ~/.claude/settings.json) with zero permission_denials and no hang. An
			// earlier version of this comment claimed a missing PermissionMode
			// causes a silent hang; that was a misdiagnosis — the 2026-07-24 stuck
			// sessions correlate with a concurrent memory-exhaustion/zombie-subprocess
			// incident (swap 100% full, orphaned claude -p processes from 4-18h
			// earlier), not a permission-mode gap. Do not add bypassPermissions here
			// without a fresh empirical repro, per ADR-001's own "don't trust
			// unverified CLI-behavior assumptions" precedent.
			triageCallOptions(s.cfg, item.PipelineMode, triageWorkDir, triageResolvedModel, func(id string) { triageConversationID = id }),
			func(usd float64, priced bool) {
				triageCostUSD = usd
				triageCostPriced = priced
				backlogkernel.LogBudgetWarningIfCrossed(itemID, "triage", item.CostBudgetThresholdUsd, existingSessions, usd)
			},
		)

		// cleanupCtx outlives shutdownCtx so DB writes succeed even during graceful
		// shutdown. Created HERE, after CallBlocking returns, not before
		// it: the LLM call above routinely takes 7-15 minutes (4 parallel research
		// subagents), so a cleanupCtx created before it would have its 10s budget
		// already expired by the time these persistence calls run below — every
		// successful triage would silently fail to ever mark the item ready. This
		// was a live, 100%-reproducible bug: see the backlog cross-platform audit.
		cleanupCtx, cleanupCancel := s.newTriageCleanupContext()
		defer cleanupCancel()

		// Persisted unconditionally, before the success/failure branches below: the
		// LLM call already incurred this cost whether or not it errored or produced
		// parseable output, so it must not be lost down either failure path. Also
		// fires when the call was unpriced (triageCostUSD == 0 in that case) so an
		// untrustworthy $0 gets recorded as unpriced rather than silently read back
		// as "genuinely free."
		if triageCostUSD > 0 || !triageCostPriced {
			if costErr := s.storage.UpdateItemSessionCost(cleanupCtx, isID, triageCostUSD, triageCostPriced); costErr != nil {
				log.Warn("[TriggerTriage] failed to persist cost", "item", itemID, "error", costErr)
			}
		}

		if triageConversationID != "" {
			if convErr := s.storage.UpdateItemSessionConversationUUID(cleanupCtx, isID, triageConversationID); convErr != nil {
				log.Warn("[TriggerTriage] failed to persist conversation uuid", "item", itemID, "error", convErr)
			}
		}

		callElapsed := time.Since(callStart)
		if callErr != nil {
			// elapsed=<duration> lets a future incident distinguish "died fast"
			// (config/parse/process error) from "ran the full 30m budget" (a real
			// hang or an upstream call that never returns) at a glance in the log,
			// without needing to cross-reference session start/end timestamps by
			// hand — exactly the reconstruction this session had to do manually for
			// the 2026-07-24 stuck-triage incident. errType classifies the error
			// into a few high-signal buckets so a grep over historical logs can
			// answer "how often do we hit each failure mode" without parsing %v text.
			errType := classifyHeadlessCallError(callErr, callElapsed, backlogkernel.TriageCallBudget)
			capturePath := s.captureHeadlessFailure(triageSessionUUID, raw)
			var fanoutErr *headless.FanoutCeilingError
			if errors.As(callErr, &fanoutErr) {
				log.Warn("[TriggerTriage] fan-out ceiling aborted triage", "item", itemID, "turns", fanoutErr.Turns, "subagents", fanoutErr.Subagents,
					"maxTurns", fanoutErr.MaxTurns, "maxSubagents", fanoutErr.MaxSubagents)
			}
			log.Error("[TriggerTriage] headless triage failed",
				"item", itemID, "elapsed", callElapsed.Round(time.Second), "errType", errType, "capture", capturePath, "error", callErr)
			if errType == "pool_saturated" && s.triageGuard.RecordPoolSaturated(itemID, s.cfg.BacklogCircuitBreakerSettings()) {
				_ = s.storage.UpdateItemSessionEndedWithReason(cleanupCtx, isID, time.Now(), endReasonTriageCircuitTripped)
				s.tripTriageCircuit(cleanupCtx, itemID, item.Title, domain.BacklogStatus(item.Status), "triage kept failing with pool saturation")
			} else {
				s.endItemSessionForCallError(cleanupCtx, isID, errType, callErr)
			}
			if capturePath != "" {
				_ = s.storage.UpdateItemSessionFailureCapture(cleanupCtx, isID, capturePath)
			}
			cleanupProvisionalTriageWorktree(itemID, triageWorktree)
			return
		}

		result, parseErr := pipeline.ParseHeadlessTriageResult(raw)
		if parseErr != nil {
			capturePath := s.captureHeadlessFailure(triageSessionUUID, raw)
			log.Error("[TriggerTriage] parse result failed",
				"item", itemID, "elapsed", callElapsed.Round(time.Second), "rawLen", len(raw), "capture", capturePath, "error", parseErr)
			// "parse_error" (not the plain UpdateItemSessionEnded): the call itself
			// succeeded but ParseHeadlessTriageResult rejected its output (e.g. the
			// model's last line was a mid-task status update instead of the final
			// JSON block). Without a classified EndReason here, BlockedNotice.tsx's
			// `session.endReason ? "Headless call failed (...)" : fallbackText`
			// check falls through to the generic "No diagnostic data recorded." even
			// though captureHeadlessFailure just wrote the full raw output to
			// capturePath — the diagnostic exists but the UI has no reason string to
			// key off, so it never links to it.
			if s.triageGuard.RecordParseError(itemID, s.cfg.BacklogCircuitBreakerSettings()) {
				_ = s.storage.UpdateItemSessionEndedWithReason(cleanupCtx, isID, time.Now(), endReasonTriageCircuitTripped)
				s.tripTriageCircuit(cleanupCtx, itemID, item.Title, domain.BacklogStatus(item.Status), "triage output could not be parsed")
			} else {
				_ = s.storage.UpdateItemSessionEndedWithReason(cleanupCtx, isID, time.Now(), "parse_error")
			}
			if capturePath != "" {
				_ = s.storage.UpdateItemSessionFailureCapture(cleanupCtx, isID, capturePath)
			}
			cleanupProvisionalTriageWorktree(itemID, triageWorktree)
			return
		}
		result.Iteration = iteration
		result.InputHash = triageResultInputHash(item, &result)
		result.Feedback = feedback

		// result.Title is LLM-controlled (ParseHeadlessTriageResult never
		// sanitizes it) and reaches a commit message, a branch name, and — below
		// — a filepath.Join path segment (PlanArtifactsPath), so it must be
		// sanitized once, up front, and every downstream use must go through
		// sanitizedTitle rather than the raw field. See sanitizeTriageTitle's
		// doc comment for the path-traversal primitive this closes.
		//
		// result.Title itself is overwritten with sanitizedTitle below, not just
		// read from it: result is JSON-marshaled and persisted as the item's
		// TriageResult a few lines down, and triageShortTitle/BacklogWorkBranchSlug
		// later read Title back out of that persisted JSON to recompute the
		// work-session branch name. If the persisted Title stayed raw, that
		// spawn-time branch computation would diverge from the sanitizedTitle
		// already used above to create the worktree/branch here — reintroducing
		// the worktree/branch drift regression BacklogWorkBranchSlug's doc
		// comment says was already fixed once.
		sanitizedTitle := sanitizeTriageTitle(result.Title, itemID)
		result.Title = sanitizedTitle

		// Commit whatever the triage prompt wrote (project_plans/<name>/ for SDD
		// mode; nothing for default mode, which writes to artifactAbsPath instead
		// — CommitChanges no-ops when the worktree isn't dirty) so the docs
		// survive past this goroutine instead of sitting uncommitted indefinitely
		// (the exact gap docs/how-to/commit-sdd-planning-artifacts.md already
		// names). Only when triageWorktree is non-nil — the itemRepoPath fallback
		// path must never auto-commit into a repo this code didn't create.
		if triageWorktree != nil {
			if commitErr := triageWorktree.CommitChanges(fmt.Sprintf("chore(sdd): planning artifacts for %s", sanitizedTitle)); commitErr != nil {
				log.Warn("[TriggerTriage] failed to commit triage artifacts", "item", itemID, "worktree", triageWorkDir, "error", commitErr)
			}
			retitleTriageWorktreeToFinalBranch(itemID, itemRepoPath, sanitizedTitle, triageWorktree)
		}

		// persistCtx gives post-git persistence writes their own fresh timeout
		// budget, started after CommitChanges/retitle's ~30s-capable git
		// subprocesses run rather than before — reusing cleanupCtx here produced
		// an intermittent "expected: ready, actual: idea" flake under
		// -race -count=5 when those git ops alone ate its budget. See
		// TestBacklogFullLifecycle_SDDTriageWorktreeIsReusedBySpawnedWorkSession's
		// "Second root cause" comment for the full history.
		persistCtx, persistCancel := s.newTriageCleanupContext()
		defer persistCancel()

		// An item must leave triage with a verifiable criterion; otherwise the owner is told
		// and the item stays at idea rather than reaching review with nothing to grade.
		if !s.ensureTriageAcceptanceCriteria(triageCaller, triageResolvedModel, triageWorkDir, item, &result) {
			_ = s.storage.UpdateItemSessionEnded(persistCtx, isID, time.Now()) //nolint:silenttransition ended-at bookkeeping only; no item status depends on it
			s.triageInFlight.Delete(itemID)
			s.notifyMissingAcceptanceCriteria(itemID, item.Title)
			return
		}

		payloadJSON, marshalErr := json.Marshal(result)
		if marshalErr != nil {
			log.Error("[TriggerTriage] marshal triage result failed", "item", itemID, "error", marshalErr)
			_ = s.storage.UpdateItemSessionEnded(persistCtx, isID, time.Now()) //nolint:silenttransition ended-at bookkeeping only; no item status depends on it
			return
		}
		// persistFailures accumulates which of the post-triage persistence steps below
		// failed. Each step already logs its own error to the log file (operator-invisible
		// in real time); if any step fails, notifyTriagePersistFailure below additionally
		// surfaces a single operator-facing notification so a failure here is never silent.
		var persistFailures []string

		if updateErr := s.storage.UpdateItemSessionTriageResult(persistCtx, isID, string(payloadJSON)); updateErr != nil {
			log.Error("[TriggerTriage] persist triage result failed", "item", itemID, "error", updateErr)
			persistFailures = append(persistFailures, "saving the triage result")
		}

		// SDD mode writes plan.md under project_plans/<name>/implementation/, not
		// flat under artifactAbsPath like the default pipeline's prompt does —
		// readPlanFile (session/backlog_review.go) only ever looks for
		// <PlanArtifactsPath>/plan.md, so this must point at the implementation/
		// subdirectory in triageWorkDir, or review/context-building silently
		// finds no plan content for every SDD-mode item (true even before this
		// change, since artifactAbsPath never held SDD's output). Keyed off
		// triageWorkDir, not triageWorktree != nil: the fallback path (worktree
		// setup failed) still runs SDD triage directly in itemRepoPath — via
		// triageWorkDir == itemRepoPath — and still needs pap to find it there.
		pap := artifactAbsPath
		if item.PipelineMode == pipelinemode.DefaultSDDPipelineModeSlug {
			pap = resolveSDDPlanArtifactsPath(triageWorkDir, sanitizedTitle)
		}
		approvalReset := false
		clearedReason := ""
		update := backlogdto.BacklogItemUpdate{
			PlanApproved:        &approvalReset,
			PlanRejectionReason: &clearedReason,
			ClearPlanRejectedAt: true,
		}
		// Only persist plan_artifacts_path when the directory triage was
		// supposed to write into actually exists on disk — never
		// unconditionally, which previously left items with a path pointing
		// at a directory nothing ever wrote to (confirmed live on 3
		// production items: the LLM wrote project_plans/<name>/ but not the
		// implementation/ subdirectory, or the directory was deleted after a
		// worktree cleanup). resolveSDDPlanArtifactsPath above already picked
		// whichever of the two observed real-world locations actually has a
		// plan.md, so this check mirrors the pre-existing auto-approve guard
		// it replaces (directory-level, not plan.md-level — default-mode
		// items' artifactAbsPath is unconditionally mkdir'd earlier in this
		// function regardless of whether triage wrote anything into it, so a
		// plan.md-level check here would wrongly treat that as "never
		// written"). Leaving the pointer nil means "don't update" to the repo
		// layer, which preserves any prior good value from an earlier
		// successful triage run rather than clearing it on a failed re-triage.
		//
		// Also gates auto-approval (opt-in: skip the manual "Approve Plan"
		// click when the item is configured to auto-approve, same precedent as
		// AutoSpawnSession/AutoCreatePR) — a triage run that produced no usable
		// plan content still leaves the item gated for a human to notice via
		// the "Retry Triage" / plan_not_approved stuck-detector paths, rather
		// than silently marking a nonexistent plan approved.
		if _, statErr := os.Stat(pap); statErr == nil {
			staleSnapshot := false
			if item.PipelineMode == pipelinemode.DefaultSDDPipelineModeSlug {
				snapDir := filepath.Join(artifactAbsPath, sddPlanSnapshotDirName)
				if durable, snapErr := snapshotSDDPlanOutOfWorktree(pap, snapDir); snapErr == nil {
					pap = durable
				} else if _, prevErr := os.Stat(snapDir); prevErr == nil {
					// Keep the earlier durable pointer rather than the ephemeral worktree path, but its content
					// predates this triage run, so it must not be auto-approved.
					log.Warn("[TriggerTriage] could not refresh SDD plan snapshot; keeping the earlier one and skipping auto-approval", "item", itemID, "error", snapErr)
					pap, staleSnapshot = snapDir, true
				} else {
					// Still exists now, so record it; it may go stale later and ApprovePlan will say so.
					log.Warn("[TriggerTriage] could not copy SDD plan out of the worktree; recording the in-worktree path", "item", itemID, "path", pap, "error", snapErr)
				}
			}
			update.PlanArtifactsPath = &pap
			if item.AutoApprovePlan && !staleSnapshot {
				approved := true
				approvedAt := time.Now()
				update.PlanApproved = &approved
				update.PlanApprovedAt = &approvedAt
			}
		} else {
			log.Warn("[TriggerTriage] plan_artifacts_path directory not created by triage — leaving plan_artifacts_path unset", "path", pap, "item", itemID, "error", statErr)
			if item.AutoApprovePlan {
				log.Warn("[TriggerTriage] auto_approve_plan set but plan artifacts path missing", "path", pap, "item", itemID, "error", statErr)
			}
		}
		applyTriageResultToUpdate(&result, &update)
		if updatedItem, updateErr := s.storage.UpdateBacklogItem(domain.WithAcActor(persistCtx, domain.AcActor{Class: domain.AcActorSystem, Source: "system"}), itemID, update, nil); updateErr == nil {
			if updatedItem != nil && len(updatedItem.ClearedAcWaivers) > 0 {
				log.Warn("re-triage dropped acceptance-criterion waivers whose text changed or disappeared", "item", itemID, "count", len(updatedItem.ClearedAcWaivers))
			}
		} else if updateErr != nil {
			log.Error("[TriggerTriage] update plan_artifacts_path failed", "item", itemID, "error", updateErr)
			persistFailures = append(persistFailures, "saving the plan artifacts path")
		}

		// Close out the ItemSession and release triageInFlight together, BEFORE the
		// status transition to Ready below — not after it, and not after the optional
		// auto-spawn further down. ended_at and triageInFlight are updated in the same
		// spot deliberately: both are inputs to the orphan-liveness check (IsTriageLive
		// / tombstoneOrphanTriageSessions above), so moving one without the other would
		// let a concurrent reconciliation sweep see "ended_at nil, not live" and
		// wrongly tombstone a session that's simply between here and its final log
		// line.
		//
		// This pair used to run AFTER the status transition ("the item's status
		// already flipped to Ready, so a caller polling on status can legitimately
		// re-trigger triage now"), which was itself the fix for the original
		// TestTriggerTriage_RefineWithFeedback CI flake (auto-spawn's I/O stretching
		// the window). But that left a second, narrower window open: a caller polling
		// storage directly (not through IsTriageLive) can observe Ready the instant
		// TransitionBacklogItemStatus returns, race ahead of this goroutine's own next
		// line, and hit a spurious AlreadyExists from the triageInFlight guard at 3a-i
		// above -- confirmed as the root cause of a full-test-suite-only (never
		// isolated) flake in TestTriggerTriage_RefineWithFeedback_ClearsRejectionReason,
		// where DB lock contention under -p made that window wide enough to hit
		// reliably. Clearing triageInFlight before the status write closes it: by the
		// time Ready is observable to any caller, this item is already re-triggerable.
		_ = s.storage.UpdateItemSessionEnded(persistCtx, isID, time.Now()) //nolint:silenttransition ended-at bookkeeping only; no item status depends on it
		s.triageInFlight.Delete(itemID)
		s.triageGuard.OnTriageSuccess(itemID)

		precondition := &backlogdto.BacklogItemPrecondition{ExpectedStatus: string(domain.BacklogStatusIdea)}
		statusAdvanced := true
		if _, transErr := s.storage.GatedTransition(persistCtx, backlogdto.TransitionRequest{
			Caller: domain.CallerTriageComplete, ItemID: itemID, To: domain.BacklogStatusReady,
			Precondition: precondition, TriggeredBy: instance.TriggeredBySystem,
		}); transErr != nil {
			log.Error("[TriggerTriage] status transition idea→ready failed", "item", itemID, "error", transErr)
			persistFailures = append(persistFailures, "advancing the item to Ready")
			statusAdvanced = false
		}

		if len(persistFailures) > 0 {
			s.notifyTriagePersistFailure(persistCtx, itemID, item.Title, persistFailures, statusAdvanced)
		}

		// Opt-in: skip the manual "Spawn Session" click when the item is configured to
		// auto-spawn. Autonomous: true bypasses the planning-approval gate the same way
		// AutoReopenForPRFix's spawn already does — a human never gets to review the plan
		// first, which is the whole point of this toggle (default false; existing manual
		// flow is unchanged unless explicitly opted in).
		if statusAdvanced && item.AutoSpawnSession {
			if _, spawnErr := s.SpawnSessionFromItem(persistCtx, connect.NewRequest(&sessionv1.SpawnSessionFromItemRequest{
				ItemId:     itemID,
				Autonomous: true,
			})); spawnErr != nil {
				log.Warn("[TriggerTriage] auto-spawn session failed", "item", itemID, "error", spawnErr)
			} else {
				log.Info("[TriggerTriage] auto-spawned work session (auto_spawn_session=true)", "item", itemID)
			}
		}

		log.Info("[TriggerTriage] headless triage complete",
			"item", itemID, "elapsed", callElapsed.Round(time.Second), "suggestions", len(result.Suggestions), "tasks", len(result.Tasks))
	}()

	return connect.NewResponse(&sessionv1.TriggerTriageResponse{
		ItemSession: backlogproto.ItemSessionToProto(is, s.buildCostLookup()),
	}), nil
}

// CancelTriage stops a running triage session for a backlog item.
// +api: backlog:cancel-triage
func (s *BacklogService) CancelTriage(
	ctx context.Context,
	req *connect.Request[sessionv1.CancelTriageRequest],
) (*connect.Response[sessionv1.CancelTriageResponse], error) {
	if s.storage == nil {
		return nil, connect.NewError(connect.CodeUnavailable, fmt.Errorf("storage not available"))
	}

	existingSessions, err := s.storage.ListItemSessions(ctx, req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("failed to list sessions: %w", err))
	}

	cancelled := false
	now := time.Now()
	for _, is := range existingSessions {
		if is.Role != string(instance.SessionRoleTriage) || is.EndedAt != nil {
			continue
		}
		if s.sessionStopper != nil {
			_ = s.sessionStopper.StopSessionByUUID(ctx, is.SessionUUID)
		}
		_ = s.storage.UpdateItemSessionEnded(ctx, is.ID, now) //nolint:silenttransition ended-at bookkeeping only; no item status depends on it
		cancelled = true
	}

	return connect.NewResponse(&sessionv1.CancelTriageResponse{Cancelled: cancelled}), nil
}

// findPriorTriageResult returns the most recent successfully-parsed triage result from
// the provided sessions, along with a boolean indicating whether one was found.
func findPriorTriageResult(sessions []backlogdto.ItemSessionSummary) (pipeline.HeadlessTriageResult, bool) {
	for i := len(sessions) - 1; i >= 0; i-- {
		is := sessions[i]
		if is.Role != string(instance.SessionRoleTriage) || is.TriageResult == "" {
			continue
		}
		var result pipeline.HeadlessTriageResult
		if jsonErr := json.Unmarshal([]byte(is.TriageResult), &result); jsonErr == nil {
			return result, true
		}
	}
	return pipeline.HeadlessTriageResult{}, false
}

// applyTriageResultToUpdate re-indexes and status-normalises the AC criteria from a
// triage result, then writes the serialized JSON into the provided update struct.
// Also applies the LLM's assessed priority and item category, when it provided valid
// ones — this is what makes triage assign labels/priority rather than leaving every
// item at DefaultBacklogPriority forever, which is otherwise indistinguishable from
// "genuinely assessed as normal" and defeats priority-ordered auto-spawn (see
// DequeueNextQueuedItems). Each field is independently optional: a missing or invalid
// value leaves the item's existing priority/category untouched rather than
// clobbering it with a zero value — same convention AcceptanceCriteria already uses
// here (an empty result means "no assessment", not "clear the existing value").
func applyTriageResultToUpdate(result *pipeline.HeadlessTriageResult, update *backlogdto.BacklogItemUpdate) {
	if len(result.AcceptanceCriteria) > 0 {
		// Re-index to ensure 0-based contiguous indices regardless of what the model output.
		for i := range result.AcceptanceCriteria {
			result.AcceptanceCriteria[i].Index = i
			// A model must never mint a waiver (nor smuggle waiver metadata); existing owner
			// waivers are carried forward by the repository, matched on criterion text.
			if result.AcceptanceCriteria[i].Status == domain.AcStatusWaived {
				result.AcceptanceCriteria[i].Status = domain.AcStatusPending
			}
			result.AcceptanceCriteria[i].WaiverReason, result.AcceptanceCriteria[i].WaivedBy, result.AcceptanceCriteria[i].WaivedAt = "", "", ""
			if result.AcceptanceCriteria[i].Status == "" {
				result.AcceptanceCriteria[i].Status = "pending"
			}
		}
		if acJSON, marshalErr := domain.SerializeAcCriteria(result.AcceptanceCriteria); marshalErr == nil {
			update.AcceptanceCriteria = &acJSON
		}
	}

	if result.Priority >= 1 && result.Priority <= 5 {
		p := result.Priority
		update.Priority = &p
	}

	// IsValidBacklogCategory also accepts "" (its own "uncategorized" convention),
	// which must NOT be treated as a real assessment here — an omitted
	// item_category means "no assessment", not "clear the existing category".
	if result.ItemCategory != "" && instance.IsValidBacklogCategory(result.ItemCategory) {
		c := result.ItemCategory
		update.Category = &c
	}
}

// triageCallOptions builds the headless call options for a triage call. Only
// sdd-mode triage gets the fan-out ceiling (ADR-029): default triage's single
// 4-subagent wave showed no material waste, so it runs unbounded as before.
func triageCallOptions(cfg *config.Config, pipelineMode, workDir, model string, onConversationID func(string)) headless.CallOptions {
	opts := headless.CallOptions{WorkDir: workDir, Model: model, MaxCostUSD: cfg.HeadlessTriageMaxCostUSDOrDefault(), OnConversationID: onConversationID}
	if pipelineMode == pipelinemode.DefaultSDDPipelineModeSlug && cfg != nil {
		opts.MaxTurns = cfg.HeadlessTriageMaxTurnsOrDefault()
		opts.MaxSubagents = cfg.HeadlessTriageMaxSubagentsOrDefault()
	}
	return opts
}

// maybeSplitOversized runs the size gate. It reports true when it split the item (the
// caller must not start a triage session), and returns FailedPrecondition when the
// item was already split so AutoRespawnTriage and repeat triggers do not loop.
func (s *BacklogService) maybeSplitOversized(ctx context.Context, item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) (bool, error) {
	if isSplitSibling(item) {
		return false, nil
	}
	already, err := s.alreadySplit(ctx, item.ID)
	if err != nil {
		return false, connect.NewError(connect.CodeInternal, fmt.Errorf("check split state: %w", err))
	}
	if already {
		return false, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("item %s was already split into sibling items; triage the siblings instead", item.ID))
	}
	maxLines, maxFiles := s.triageSplitBudget()
	est := estimateItemScope(item, sessions, git.FileStatsBetween)
	n := siblingCount(est, maxLines, maxFiles)
	if n < 2 {
		return false, nil
	}
	if _, err := s.splitOversizedItem(ctx, item, est, n); err != nil {
		return false, connect.NewError(connect.CodeInternal, fmt.Errorf("split oversized item: %w", err))
	}
	return true, nil
}
