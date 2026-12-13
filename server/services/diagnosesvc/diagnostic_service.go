// Package diagnosesvc serves the DiagnosticService RPCs of "Diagnose & Nudge": it assembles
// the context bundle (session/diagnose) and dispatches the diagnostic session.
package diagnosesvc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"connectrpc.com/connect"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/adapters"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/diagnose"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/external"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/gitprovider"
	"github.com/tstapler/stapler-squad/session/instance"
)

// DiagnosticSpawner is the narrow slice of *SessionService DiagnosticService
// needs to dispatch a hidden, one-shot diagnostic agent — mirrors
// session.ReviewGateSpawner's shape for the sibling dispatch case.
type DiagnosticSpawner interface {
	SpawnDiagnosticSession(ctx context.Context, item *backlogdto.BacklogItemData, prompt string) (*instance.Instance, error)
}

// DiagnosticService backs the DiagnosticService RPCs for "Diagnose & Nudge"
// (backlog item 68964304): AssembleDiagnosticBundle (read) and
// DispatchDiagnose (write), mirroring GuidanceRequestService's read/write
// split. Instance lookup for linked-session state uses the same
// poller-then-external-discovery fallback chain as TerminalService.
type DiagnosticService struct {
	storage      *session.Storage
	spawner      DiagnosticSpawner
	poller       *session.ReviewQueuePoller
	extDiscovery *external.ExternalSessionDiscovery
}

// NewDiagnosticService creates a DiagnosticService. spawner may be nil in
// tests exercising only AssembleDiagnosticBundle. Wire poller/extDiscovery
// after construction via SetPoller/SetExternalDiscovery.
func NewDiagnosticService(storage *session.Storage, spawner DiagnosticSpawner) *DiagnosticService {
	return &DiagnosticService{storage: storage, spawner: spawner}
}

// SetPoller wires the live-instance poller for linked-session lookup.
func (d *DiagnosticService) SetPoller(p *session.ReviewQueuePoller) {
	d.poller = p
}

// SetExternalDiscovery wires external session discovery (mux-enabled sessions).
func (d *DiagnosticService) SetExternalDiscovery(disc *external.ExternalSessionDiscovery) {
	d.extDiscovery = disc
}

// findInstance mirrors TerminalService.findInstance's poller ->
// external-discovery fallback chain.
func (d *DiagnosticService) findInstance(id string) *instance.Instance {
	if d.poller != nil {
		if inst := d.poller.FindInstance(id); inst != nil {
			return inst
		}
	}
	if d.extDiscovery != nil {
		if inst := d.extDiscovery.GetSession(id); inst != nil {
			return inst
		}
	}
	return nil
}

// +api: session:diagnose-assemble-bundle
// AssembleDiagnosticBundle builds the context bundle for item_id.
func (d *DiagnosticService) AssembleDiagnosticBundle(
	ctx context.Context,
	req *connect.Request[sessionv1.AssembleDiagnosticBundleRequest],
) (*connect.Response[sessionv1.AssembleDiagnosticBundleResponse], error) {
	if req.Msg.ItemId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("item_id is required"))
	}
	item, err := d.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item not found: %w", err))
	}

	bundle, err := d.buildBundle(ctx, item)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	prompt := bundle.Prompt()
	return connect.NewResponse(&sessionv1.AssembleDiagnosticBundleResponse{
		ItemId:          item.ID,
		Prompt:          prompt,
		Compacted:       bundle.Compacted,
		EstimatedTokens: int32(diagnose.EstimateTokens(prompt)), //#nosec G115 -- estimate, bounded by maxDiagnosticBundleBytes
	}), nil
}

// +api: session:diagnose-dispatch
// DispatchDiagnose spawns a hidden, one-shot diagnostic session carrying the
// assembled bundle. See DiagnosticService's doc comment for the
// nudge-eligibility handling.
func (d *DiagnosticService) DispatchDiagnose(
	ctx context.Context,
	req *connect.Request[sessionv1.DispatchDiagnoseRequest],
) (*connect.Response[sessionv1.DispatchDiagnoseResponse], error) {
	if req.Msg.ItemId == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("item_id is required"))
	}
	if d.spawner == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("diagnostic dispatch is not configured"))
	}
	item, err := d.storage.GetBacklogItem(ctx, req.Msg.ItemId)
	if err != nil {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("backlog item not found: %w", err))
	}

	bundle, err := d.buildBundle(ctx, item)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, err)
	}

	nudgeAllowed, nudgeDisallowedReason := d.evaluateNudgeEligibility(ctx, item.ID, req.Msg.StuckReason, req.Msg.NudgeTargetSessionUuid)

	prompt := buildDiagnosePrompt(bundle, req.Msg.NudgeTargetSessionUuid, string(adapters.FromProtoStuckReason(req.Msg.StuckReason)), nudgeAllowed, nudgeDisallowedReason)
	inst, spawnErr := d.spawner.SpawnDiagnosticSession(ctx, item, prompt)
	if spawnErr != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("dispatch diagnostic session: %w", spawnErr))
	}

	if _, createErr := d.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: inst.UUID,
		SessionRole: instance.SessionRoleDiagnose,
	}); createErr != nil {
		log.Warn("[DiagnosticService] failed to link diagnostic ItemSession", "item", item.ID, "session", inst.UUID, "err", createErr)
	}

	return connect.NewResponse(&sessionv1.DispatchDiagnoseResponse{
		DiagnosticSessionUuid: inst.UUID,
		NudgeAllowed:          nudgeAllowed,
		NudgeDisallowedReason: nudgeDisallowedReason,
	}), nil
}

// evaluateNudgeEligibility applies AC2's two-part gate: the item's
// cap/cooldown (session.DiagnoseNudgeAllowed) and the target's current
// idle-status (autonomous.CheckNudgeEligible). No target, or no stuck reason to
// key the cap on, means diagnose-only — nudgeAllowed is false, not an error.
// The write-time pane-ownership re-verification
// (instance.VerifyPaneOwnershipBeforeWrite) happens later, immediately before
// the actual nudge write — see the diagnose_nudge_session MCP tool.
func (d *DiagnosticService) evaluateNudgeEligibility(ctx context.Context, itemID string, stuckReason sessionv1.StuckReason, targetSessionUUID string) (allowed bool, disallowedReason string) {
	if targetSessionUUID == "" {
		return false, "no nudge target specified"
	}
	if stuckReason == sessionv1.StuckReason_STUCK_REASON_UNSPECIFIED {
		return false, "no stuck reason specified — nudge cap cannot be evaluated"
	}
	allowed, disallowedReason, err := d.storage.DiagnoseNudgeAllowed(ctx, itemID, adapters.FromProtoStuckReason(stuckReason))
	if err != nil {
		return false, fmt.Sprintf("could not evaluate nudge eligibility: %v", err)
	}
	if !allowed {
		return false, disallowedReason
	}
	target := d.findInstance(targetSessionUUID)
	if target == nil {
		return false, "nudge target session not found or not live"
	}
	if eligErr := autonomous.CheckNudgeEligible(target); eligErr != nil {
		return false, eligErr.Error()
	}
	return true, ""
}

// buildDiagnosePrompt wraps the assembled bundle with the dispatched agent's
// instructions: which MCP tools it may call, and whether a nudge is in its
// action space right now (AC2/AC4 — action-space narrowing is enforced here
// in the prompt as well as by the diagnose_nudge_session tool itself
// refusing a disallowed nudge, defense in depth).
func buildDiagnosePrompt(bundle diagnose.DiagnosticBundle, nudgeTargetUUID, stuckReason string, nudgeAllowed bool, nudgeDisallowedReason string) string {
	var sb strings.Builder
	sb.WriteString("You are a diagnostic agent investigating a backlog item. You have been given a context bundle below.\n\n")
	sb.WriteString("For stuck reasons, remediation attempts and live CI state beyond this bundle, call get_backlog_stuck_report with the item id before concluding.\n\n")
	sb.WriteString("Based on the evidence, decide ONE of:\n")
	sb.WriteString("1. File a backlog item via create_backlog_item with concrete evidence (log lines, timestamps, session UUIDs) if you find a genuine product/infra defect.\n")
	sb.WriteString("2. Post a diagnostic note via post_backlog_update if the situation is inconclusive or informational only.\n")
	if nudgeAllowed {
		fmt.Fprintf(&sb, "3. Nudge the linked session via diagnose_nudge_session if it is a simple stall — a session that just needs redirection, not a bug. Call it with session_id=%q and stuck_reason=%q.\n", nudgeTargetUUID, stuckReason)
	} else {
		fmt.Fprintf(&sb, "3. Nudging is NOT available for this dispatch (%s) — do not attempt resume_session/steer_session/write_to_session/diagnose_nudge_session on it. File a bug or post a note instead.\n", nudgeDisallowedReason)
	}
	fmt.Fprintf(&sb, "4. If there is NO live session to nudge and the open %q row has exhausted its automated retries on a mechanical problem (e.g. a PR merge conflict that only needs a rebase), call diagnose_reset_remediation with stuck_reason=%q so the next reconcile tick spawns a fresh fix session. Do not use it for a genuine defect.\n", stuckReason, stuckReason)
	sb.WriteString("5. Independently of the above, call suggest_workflow_action to recommend an operator action on the item (e.g. move it back to ready); nothing is applied automatically.\n")
	sb.WriteString("6. If the root cause is a gap in the stapler-squad harness itself (not the item's own code), call report_harness_gap to file a linked harness:bug item.\n")
	sb.WriteString("\nWhen you conclude your investigation, call submit_diagnosis_result exactly once with your outcome and evidence (pass filed_item_id when you filed a bug).\n\n")
	sb.WriteString(bundle.Prompt())
	return sb.String()
}

// buildBundle gathers item/AC/history/verdicts/linked-session/git data and
// hands it to diagnose.BuildDiagnosticBundle (the pure assembly/compaction
// logic — see session/diagnose/diagnose_bundle.go).
func (d *DiagnosticService) buildBundle(ctx context.Context, item *backlogdto.BacklogItemData) (diagnose.DiagnosticBundle, error) {
	acCriteria, acErr := domain.ParseAcCriteria(item.AcceptanceCriteria)
	if acErr != nil {
		log.Warn("[DiagnosticService] ParseAcCriteria failed", "item", item.ID, "err", acErr)
	}

	history, err := d.storage.ListActivityNotesForItem(ctx, item.ID)
	if err != nil {
		log.Warn("[DiagnosticService] ListActivityNotesForItem failed", "item", item.ID, "err", err)
	}

	verdictSummaries, err := d.storage.GetRecentReviewVerdictSummaries(ctx, item.ID, 5)
	if err != nil {
		log.Warn("[DiagnosticService] GetRecentReviewVerdictSummaries failed", "item", item.ID, "err", err)
	}
	verdicts := make([]diagnose.DiagnosticReviewVerdict, 0, len(verdictSummaries))
	for _, v := range verdictSummaries {
		verdicts = append(verdicts, diagnose.DiagnosticReviewVerdict{Outcome: v.OverallOutcome, Summary: v.Summary, CreatedAt: v.CreatedAt})
	}

	linked, gitDiff, gitDiffTruncated, gitLog := d.buildLinkedSessions(ctx, item.ID)

	in := diagnose.DiagnosticBundleInput{
		ItemID:           item.ID,
		ItemTitle:        item.Title,
		ItemDescription:  item.Description,
		ItemStatus:       item.Status,
		AcCriteria:       acCriteria,
		ActivityHistory:  history,
		ReviewVerdicts:   verdicts,
		LinkedSessions:   linked,
		GitDiff:          gitDiff,
		GitDiffTruncated: gitDiffTruncated,
		GitLog:           gitLog,
	}
	return diagnose.BuildDiagnosticBundle(in), nil
}

// buildLinkedSessions resolves each of item's ItemSessions to a
// DiagnosticLinkedSession (live status/program from the poller if the
// session is still running, branch from its worktree row) and picks the
// first session with a resolvable worktree to source the bundle's git
// diff/log from — extracted from buildBundle purely to stay under the
// funlen gate; this is not independently reusable.
func (d *DiagnosticService) buildLinkedSessions(ctx context.Context, itemID string) (linked []diagnose.DiagnosticLinkedSession, gitDiff string, gitDiffTruncated bool, gitLog string) {
	itemSessions, err := d.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		log.Warn("[DiagnosticService] ListItemSessions failed", "item", itemID, "err", err)
	}
	linked = make([]diagnose.DiagnosticLinkedSession, 0, len(itemSessions))
	for _, is := range itemSessions {
		ls := diagnose.DiagnosticLinkedSession{SessionUUID: is.SessionUUID, Role: is.Role, LastActivity: lastActivityFor(is)}
		if inst := d.findInstance(is.SessionUUID); inst != nil {
			if ctrl := inst.GetController(); ctrl != nil {
				status, _ := ctrl.GetCurrentStatus() // second value is a description string, not an error
				ls.Status = status.String()
			}
			ls.Program = inst.Snapshot().Program
			ls.RecentLog = readRecentSessionLog(is.SessionUUID)
		}
		if wt, wtErr := d.storage.GetWorktreeDataBySessionUUID(ctx, is.SessionUUID); wtErr == nil {
			ls.Branch = wt.BranchName
			if gitDiff == "" && wt.WorktreePath != "" {
				gitDiff, gitDiffTruncated, _ = pipeline.GetGitDiff(ctx, wt.WorktreePath, wt.BaseCommitSHA)
				gitLog = gitLogSummary(ctx, wt.WorktreePath, wt.BaseCommitSHA, wt.BranchName)
			}
		}
		linked = append(linked, ls)
	}
	return linked, gitDiff, gitDiffTruncated, gitLog
}

// lastActivityFor picks the best available "last activity" timestamp for an
// ItemSession, in descending order of freshness — LastProgressAt refreshes
// on every report_progress call, LastCommitAt only on new commits, CreatedAt
// as the final fallback so the field is never a zero time.
func lastActivityFor(is backlogdto.ItemSessionSummary) time.Time {
	if is.LastProgressAt != nil {
		return *is.LastProgressAt
	}
	if is.LastCommitAt != nil {
		return *is.LastCommitAt
	}
	return is.CreatedAt
}

// maxRecentLogBytes bounds how much of a session's own log file
// readRecentSessionLog tails — kept well under maxDiagnosticBundleBytes
// since a bundle can have several linked sessions.
const maxRecentLogBytes = 20_000

// readRecentSessionLog best-effort-tails the last maxRecentLogBytes of
// sessionUUID's own log file (log.GetSessionLogFilePath) — "" (not an error)
// if the file doesn't exist or can't be read, since a diagnostic bundle
// degrades gracefully rather than failing over missing logs.
func readRecentSessionLog(sessionUUID string) string {
	path, err := log.GetSessionLogFilePath(nil, sessionUUID)
	if err != nil {
		return ""
	}
	f, err := os.Open(path) //#nosec G304 -- path is built from a sanitized session UUID via GetSessionLogFilePath
	if err != nil {
		return ""
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return ""
	}
	size := info.Size()
	offset := int64(0)
	if size > maxRecentLogBytes {
		offset = size - maxRecentLogBytes
	}
	if _, err := f.Seek(offset, 0); err != nil {
		return ""
	}
	buf := make([]byte, size-offset)
	n, readErr := io.ReadFull(f, buf)
	if readErr != nil && !errors.Is(readErr, io.ErrUnexpectedEOF) && !errors.Is(readErr, io.EOF) {
		return ""
	}
	return string(buf[:n])
}

// gitLogOneLineCommits caps how many commits gitLogSummary includes.
const gitLogOneLineCommits = 30

// onelineSHALen is git's minimum --oneline abbreviation; git lengthens it for large repos, so
// a very large repository's summary now shows the minimum instead.
const onelineSHALen = 7

func onelineSHA(sha backend.CommitSHA) string {
	if len(sha) > onelineSHALen {
		return string(sha[:onelineSHALen])
	}
	return string(sha)
}

// gitLogSummary returns a bounded one-line-per-commit log of baseSHA..headRef in
// dir, best-effort ("" on any error) — mirrors GetGitDiff's own
// best-effort-on-failure convention for supplementary (not load-bearing)
// bundle content.
func gitLogSummary(ctx context.Context, dir, baseSHA, headRef string) string {
	if dir == "" || baseSHA == "" || headRef == "" {
		return ""
	}
	logCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	entries, err := gitprovider.Backend().Log(logCtx, backend.Local{Root: backend.RepoRoot(dir)}, backend.LogRequest{
		Limit: gitLogOneLineCommits,
		Range: backend.RangeSpec{Exclude: backend.RefName(baseSHA), Include: backend.RefName(headRef)},
	})
	if err != nil {
		return ""
	}
	lines := make([]string, len(entries))
	for i, e := range entries {
		lines[i] = onelineSHA(e.SHA) + " " + e.Subject
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
