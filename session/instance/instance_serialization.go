package instance

// instance_serialization.go contains serialization/deserialization functions
// for converting between Instance and its on-disk representation (InstanceData).
// InstanceData, GitWorktreeData, and DiffStatsData are defined in storage.go.

import (
	"context"
	"fmt"
	"log/slog"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tagging"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// remoteTransportResolver is the process-wide lookup a restored remote session resolves its
// transport through. The server installs it once the remote registry exists; a record loaded
// earlier resolves on its first command, because the lazy target reads this on every call.
var remoteTransportResolver atomic.Pointer[proccontract.RemoteTransportResolver] //nolint:gochecknoglobals

// SetRemoteTransportResolver installs the lookup restored remote sessions use to reach their host.
func SetRemoteTransportResolver(r proccontract.RemoteTransportResolver) {
	remoteTransportResolver.Store(&r)
}

func resolveRemoteTransport(name string) (proccontract.RemoteTransport, error) {
	r := remoteTransportResolver.Load()
	if r == nil || *r == nil {
		return nil, proccontract.ErrRemoteResolverNotWired
	}
	return (*r)(name)
}

// remoteNameOf is the saved remote name behind target, empty for a local target.
func remoteNameOf(target proccontract.ExecutionTarget) string {
	if remote, ok := target.(proccontract.RemoteExecutionTarget); ok {
		return remote.Target().Name
	}
	return ""
}

// loggedMissingWorktree suppresses repeat "worktree directory missing"
// warnings for a session whose on-disk status is never persisted back as
// Paused (see instanceFromData) — every health-check LoadInstances() tick
// (session/autonomous/health.go, ~15s) constructs a brand-new, throwaway Instance from
// disk (see health.go's checkSingleSession comment) and re-detects the same
// missing worktree, so an Instance-scoped flag can't dedupe across ticks the
// way this package-level map does; it must outlive any single Instance
// object. Keyed by session title, cleaned up by clearLoggedMissingWorktree
// on session deletion (Storage.DeleteInstance/DeleteAllInstances) so it
// doesn't grow unboundedly over the process's lifetime — the earlier version
// of this map had no such cleanup, which was a real (if slow) leak.
var loggedMissingWorktree sync.Map //nolint:gochecknoglobals

// clearLoggedMissingWorktree removes title's dedup entry, if any. Called
// when a session is deleted so the map doesn't retain an entry for a title
// that no longer exists.
func ClearLoggedMissingWorktree(title string) {
	loggedMissingWorktree.Delete(title)
}

// worktreeMissingLevel picks the level for the "worktree directory missing"
// log line: Warn the first time a given session title has been seen, Debug
// on any repeat (see loggedMissingWorktree). Returning a level rather than a
// bound *slog.Logger method keeps this directly unit-testable — method
// values aren't comparable.
func worktreeMissingLevel(alreadyLogged bool) slog.Level {
	if alreadyLogged {
		return slog.LevelDebug
	}
	return slog.LevelWarn
}

// ToInstanceData converts an Instance to its serializable form
//
// Builds a fresh snapshot via sendSyncErr rather than reading the cached
// Snapshot(): callers like Storage.UpdateInstance/SaveInstancesSync routinely
// mutate exported fields (Tags, Category, ...) directly and expect the very
// next ToInstanceData() call to reflect that — Snapshot()'s cache only
// refreshes when an actor command republishes it, so those direct-mutation
// callers would see stale data (caught by TestStorage_UpdateInstance /
// TestStorage_SaveInstancesSync). Routing the build through sendSyncErr gets
// a fresh buildSnapshot(s.inst) (current field values, actor-mutation or not)
// while still serializing against concurrent actor commands: with a live
// actor this blocks until the mailbox delivers it, matching every other
// actor command's ordering; with no live actor (tests, pre-NewLiveInstance)
// it runs synchronously on the calling goroutine, same as before.
// Do not call from within a sendSyncErr/send/sendCtxValue closure — see actor.go.
// gitManager and claudeSession sub-objects have their own synchronisation.
// tymuxSessionID returns the daemon session id to persist, or "" for a
// non-tymux backend or a not-yet-started session.
func (i *Instance) tymuxSessionID() string {
	i.pmMu.Lock()
	pm := i.processManager
	i.pmMu.Unlock()
	if r, ok := proccontract.CapabilityOf[proccontract.DaemonSessionIDReporter](pm); ok {
		return r.DaemonSessionID()
	}
	return ""
}

func (i *Instance) ToInstanceData() domain.InstanceData {
	snap, err := sendSyncValue(i, func(s *instanceState) (*domain.InstanceSnapshot, error) {
		// i.mu guards buildSnapshot here too: legacy setters (MarkViewed & co.)
		// mutate fields directly under i.mu.Lock() from outside the actor — see
		// record.Attach's doc comment.
		s.inst.mu().Lock()
		snap := BuildSnapshot(s.inst)
		s.inst.mu().Unlock()
		return snap, nil
	})
	if err != nil {
		// The actor was stopped (session deleted/cancelled) before it ran the
		// command, so the closure never ran. Callers such as the creation
		// pipeline's setPhase can still legitimately persist after that.
		i.mu().Lock()
		snap = BuildSnapshot(i)
		i.mu().Unlock()
	}

	data := domain.InstanceData{
		Title:               snap.Title,
		UUID:                snap.UUID,
		Path:                snap.Path,
		WorkingDir:          snap.WorkingDir,
		Branch:              snap.Branch,
		Status:              snap.Status,
		Height:              snap.Height,
		Width:               snap.Width,
		CreatedAt:           snap.CreatedAt,
		UpdatedAt:           time.Now(),
		Program:             snap.Program,
		AutoYes:             snap.AutoYes,
		AutoApprove:         snap.AutoApprove,
		Prompt:              snap.Prompt,
		InitialPrompt:       snap.InitialPrompt,
		InitialPromptSentAt: snap.InitialPromptSentAt,
		Category:            snap.Category,
		Note:                snap.Note,
		IsExpanded:          snap.IsExpanded,
		Tags:                snap.Tags, // Include tags in serialization
		// ADR-002 tag provenance — see Instance.RuleTagProvenance/SuppressedRuleTags.
		RuleTagProvenance:  snap.RuleTagProvenance,
		SuppressedRuleTags: snap.SuppressedRuleTags,
		SessionType:        snap.SessionType,
		TmuxPrefix:         snap.TmuxPrefix,
		TmuxTitle:          snap.TmuxTitle,
		TmuxServerSocket:   snap.TmuxServerSocket,
		TymuxSessionID:     i.tymuxSessionID(),
		// Backend — see InstanceSnapshot.Backend.
		Backend:                   snap.Backend,
		LastTerminalUpdate:        snap.LastTerminalUpdate,
		LastMeaningfulOutput:      snap.LastMeaningfulOutput,
		LastOutputSignature:       snap.LastOutputSignature,
		LastAddedToQueue:          snap.LastAddedToQueue,
		LastViewed:                snap.LastViewed,
		LastAcknowledged:          snap.LastAcknowledged,
		CreationProgressUpdatedAt: snap.CreationProgressUpdatedAt,
		// Prompt detection and interaction tracking
		LastPromptDetected:   snap.LastPromptDetected,
		LastPromptSignature:  snap.LastPromptSignature,
		LastUserResponse:     snap.LastUserResponse,
		ProcessingGraceUntil: snap.ProcessingGraceUntil,
		// GitHub integration fields
		GitHubPRNumber:  snap.GitHub.GitHubPRNumber,
		GitHubPRURL:     snap.GitHub.GitHubPRURL,
		GitHubOwner:     snap.GitHub.GitHubOwner,
		GitHubRepo:      snap.GitHub.GitHubRepo,
		GitHubHost:      snap.GitHub.GitHubHost,
		GitHubSourceRef: snap.GitHub.GitHubSourceRef,
		ClonedRepoPath:  snap.GitHub.ClonedRepoPath,
		// GitHub integration fields
		GitHubIsFork: snap.GitHub.GitHubIsFork,
		// PR status fields (populated by PRStatusPoller)
		GitHubPRState:          snap.GitHub.GitHubPRState,
		GitHubPRIsDraft:        snap.GitHub.GitHubPRIsDraft,
		GitHubPRPriority:       snap.GitHub.GitHubPRPriority,
		GitHubApprovedCount:    snap.GitHub.GitHubApprovedCount,
		GitHubChangesReqCount:  snap.GitHub.GitHubChangesReqCount,
		GitHubCheckConclusion:  snap.GitHub.GitHubCheckConclusion,
		GitHubPRStatusTerminal: snap.GitHub.GitHubPRStatusTerminal,
		LastPRStatusCheck:      snap.GitHub.LastPRStatusCheck,
		PRs:                    snap.GitHub.PRs,
		LegacyPRUnrepresented:  snap.GitHub.LegacyPRUnrepresented,
		HasPRLinks:             snap.GitHub.HasPRLinks,
		TerminalClearPending:   i.prState.TerminalClearPending(),
		// Crew autonomy mode
		AutonomousMode: snap.Autonomous.AutonomousMode,
		// Checkpoint metadata
		Checkpoints:            snap.Checkpoints,
		ActiveCheckpoint:       snap.ActiveCheckpoint,
		ForkedFromID:           snap.ForkedFromID,
		RestartedFromSessionID: snap.RestartedFromSessionID,
		// History file linkage
		HistoryFilePath:            snap.HistoryFilePath,
		EverHadConversationHistory: snap.EverHadConversationHistory,
		LastReviveOutcome:          string(snap.LastReviveOutcome),
		// One-shot mode
		OneShot: snap.OneShot,
		// Hidden (system/background) flag
		Hidden: snap.Hidden,
		Pinned: snap.Pinned,
		// Project association
		ProjectID: snap.ProjectID,
		// Full launch command for diagnostics
		LaunchCommand: snap.LaunchCommand,
		// MCP server URL for re-injection on restart
		MCPServerURL: snap.MCPServerURL,
		// Pause reason — persisted so it survives restarts
		PauseReason: snap.PauseReason,
		// Exit reason — persisted so a Crashed banner survives restarts
		ExitReason: snap.ExitReason,
		// Workflow linkage and archive state
		WorkflowID: snap.WorkflowID,
		ArchivedAt: snap.ArchivedAt,
		RemoteName: remoteNameOf(i.executionTarget()),
	}

	// Only include worktree data if gitWorktree is initialized
	if i.gitManager.HasWorktree() {
		data.Worktree = domain.GitWorktreeData{
			RepoPath:      i.gitManager.GetRepoPath(),
			WorktreePath:  i.gitManager.GetWorktreePath(),
			SessionName:   snap.Title,
			BranchName:    i.gitManager.GetBranchName(),
			BaseCommitSHA: i.gitManager.GetBaseCommitSHA(),
		}
	}

	// Only include diff stats if they exist
	// GetDiffStats takes gm.mu; the bare field races with SetDiffStats.
	if ds := i.gitManager.GetDiffStats(); ds != nil {
		data.DiffStats = domain.DiffStatsData{
			Added:   ds.Added,
			Removed: ds.Removed,
			Content: ds.Content,
		}
	}

	// Include Claude session data if it exists
	if claudeData := i.GetClaudeSession(); claudeData != nil {
		data.ClaudeSession = *claudeData
	}
	// Always wire the squad session ID from Instance.UUID so the API response
	// always carries both identifiers in the ClaudeSession sub-object.
	data.ClaudeSession.SquadSessionID = snap.UUID
	data.ConversationClearedUUID, data.ConversationClearedAt = record.ClearedConversation(&i.rec)
	data.PiSession = i.piState.Data()

	return data
}

// FromInstanceData creates a new Instance from serialized data
// FromInstanceData reconstructs an *Instance from persisted data, starting it
// synchronously (hot-attaching to an already-live tmux session or cold-restoring
// one) before returning. Use for on-demand single-instance loads (e.g.
// Registry.Acquire) where the caller needs a ready instance immediately.
//
// Bulk startup loads should use instanceFromData(data, true) via LoadInstances
// instead — starting every instance synchronously here is what made server
// startup block on restoring all sessions (including cold-relaunching every
// dead one) before the HTTP server could bind. See server/dependencies.go's
// "Step 6" background goroutine, which already exists to start un-started
// instances asynchronously once the deferred path skips Start() here.
func FromInstanceData(data domain.InstanceData) (*Instance, error) {
	return instanceFromData(data, false)
}

// FromInstanceDataDeferred reconstructs an *Instance without starting it (no
// PTY spawn, no cold-restore, no goroutines) — LoadInstances' bulk-startup
// path, exported for an on-demand, read-only "shadow" instance bound to the
// same backend/session identity as the persisted record. Lets a caller ask a
// truth question (IsBackendProcessAlive()) or act on the real session
// (KillSession()) for a sessionUUID the live in-memory registry doesn't have
// tracked — see SessionService.findConfirmedLiveInstance.
func FromInstanceDataDeferred(data domain.InstanceData) (*Instance, error) {
	return instanceFromData(data, true)
}

// migrateCorruptedPath fixes paths from before defensive tilde expansion was added,
// e.g. "/absolute/path/~/other/path". It returns data.Path unchanged when no fix applies.
func migrateCorruptedPath(data domain.InstanceData) string {
	migratedPath := data.Path
	idx := strings.Index(data.Path, "/~/")
	if idx < 0 {
		return migratedPath
	}
	log.Warn("migrating corrupted path for instance", "session", data.Title, "path", data.Path)
	tildePath := data.Path[idx+1:] // skip the leading "/"
	usr, err := user.Current()
	if err != nil {
		log.Error("failed to expand corrupted path", "session", data.Title, "err", err)
		return migratedPath
	}
	migratedPath = filepath.Join(usr.HomeDir, tildePath[2:])
	log.Info("migrated corrupted path", "session", data.Title, "from", data.Path, "to", migratedPath)
	return migratedPath
}

// migrateCategoryToTags converts a legacy Category to Tags when Tags is empty.
// Supports both simple ("Work") and nested ("Work/Frontend") categories.
func migrateCategoryToTags(data domain.InstanceData) []string {
	if len(data.Tags) == 0 && data.Category != "" {
		log.Info("migrating category to tags", "category", data.Category, "session", data.Title)
		return []string{data.Category}
	}
	return data.Tags
}

// resolveRestoredBackend pins a restored instance's backend when none was persisted.
func resolveRestoredBackend(instance *Instance, data domain.InstanceData) {
	if instance.Backend == "" {
		sessionName := tmux.NewSessionName(data.TmuxNameTitle(), tmux.TmuxPrefix).String()
		if _, ok := config.LoadConfig().GetTymuxSessionOverride(sessionName); ok {
			instance.Backend = proccontract.ResolveSessionBackendForTitle(config.LoadConfig(), instance.Title, "")
		}
	}
	if instance.Backend == "" && data.TymuxSessionID != "" {
		// A daemon id proves the record ran on tymux; don't let a changed
		// process-wide default drop it onto another backend.
		instance.Backend = domain.BackendTymux
	}
	// Other persisted sessions predate backend pinning and were tmux; no later global selection
	// (tymux or native) may re-route them, or their stream, to another backend.
	if sel := proccontract.GetSelectedBackend(); instance.Backend == "" && sel != "" && sel != domain.BackendTmux {
		instance.Backend = domain.BackendTmux
	}
}

// pauseIfWorktreeMissing marks a restored, non-paused instance as paused when its
// worktree directory is gone from disk.
func pauseIfWorktreeMissing(instance *Instance) {
	// Check if the worktree still exists on disk if the instance is not paused or hibernated.
	// No mutex is needed here because the instance is not yet shared.
	if !instance.Paused() && !instance.Hibernated() && instance.gitManager.HasWorktree() {
		worktreePath := instance.gitManager.GetWorktreePath()
		// A remote worktree is left to the async health check: asking its host here would block the
		// load on a round trip of up to 30s per session.
		wt := instance.gitManager.GetWorktree()
		if wt.IsRemote() {
			return
		}
		if exists, err := wt.DirExists(); err == nil && !exists {
			// Worktree has been deleted — use transitionTo so the state machine is respected.
			_, alreadyLogged := loggedMissingWorktree.LoadOrStore(instance.Title, struct{}{})
			level := worktreeMissingLevel(alreadyLogged)
			logger := log.ForSession(instance.Title)
			warnOrDebug := func(msg string, args ...any) { logger.Log(context.Background(), level, msg, args...) }
			warnOrDebug("worktree directory missing, marking as paused", "path", worktreePath)
			if err := instance.transitionTo(context.Background(), domain.Paused); err != nil {
				// If the transition is somehow invalid (e.g. already Stopped), fall back to loadStatus.
				warnOrDebug("could not transition to paused via state machine, using loadStatus", "err", err)
				instance.loadStatus(domain.Paused)
			}
		}
	}
}

// restoreStoppedInstance wires a Stopped record's tmux session and recovers it to
// Active only when the pane is genuinely alive and the session is not archived or one-shot.
func restoreStoppedInstance(instance *Instance, deferStart bool) {
	// Wire the tmux session object so IsAlive() can be called.
	instance.wireTmuxSession(proccontract.ShellLaunch(instance.Program))
	// If the underlying tmux session is still alive (e.g. server crashed mid-write
	// or exit callback fired falsely), recover it rather than leave it stuck as
	// Stopped. IsAlive() alone can't see remain-on-exit: it keeps the tmux
	// session/pane around as a dead placeholder after the wrapped program exits
	// (same distinction PaneProcessDead() draws for the health checker, see
	// instance_tmux.go), so without the pane-exit check below, every session the
	// health checker had just legitimately marked Stopped would be revived right
	// back to Active on the very next LoadInstances() -- SessionHealthChecker's
	// tick calls LoadInstances() every poll, so this raced the exact fix in
	// session/autonomous/health.go that makes freshly-created sessions reach Stopped promptly.
	//
	// Skip this probe entirely for archived sessions: ArchivedAt is set only by
	// archiveItemWorkSessions, which explicitly kills the tmux pane at archive
	// time (see review_queue_poller.go's shouldSkipSession doc comment) -- there
	// is no scenario where an archived session's pane is secretly still alive.
	// Without this skip, every LoadInstances() call (the 15s health-check tick,
	// most MCP tools, many RPC handlers) paid two uncached tmux subprocess spawns
	// (PaneExitStatus + IsAlive) per archived session -- on one real deployment
	// this was 280 archived-but-Stopped sessions out of 282 total Stopped, i.e.
	// ~560 needless subprocess spawns on every single LoadInstances() call,
	// which pprof's fork-pressure monitor flagged as a sustained "critical"
	// spawn/failure rate (subprocess failures/spawns >> the exec-gate's timeout
	// budget once a couple thousand archived sessions accumulate).
	//
	// Also skip for one-shot sessions (backlog:triage/backlog:review tags, see
	// IsOneShot): session_driver.go's handleStoppedStatus already treats their
	// Stopped status as terminal and deliberately does not retry them
	// ("BacklogLifecycleListener handles this; driver exits cleanly"). Reviving
	// one here contradicts that decision and respawns the same one-shot
	// `claude -p --resume ...` invocation, which exits almost immediately and
	// gets killed again -- an endless ~60s kill/respawn loop observed in
	// production for an archived backlog item's stale review session, whose own
	// ArchivedAt was nil (set only by archiveItemWorkSessions, which this old
	// session predates) so only this check protects it.
	if instance.ArchivedAt != nil || IsOneShot(instance) {
		instance.started().Store(true)
	} else {
		paneExited := false
		if r, ok := proccontract.CapabilityOf[proccontract.ExitStatusReporter](instance.processManager); ok {
			_, _, paneExited = r.PaneExitStatus()
		}
		if instance.processManager.IsAlive() && !paneExited {
			log.Warn("session stored as stopped but tmux is alive, recovering to active", "session", instance.Title)
			instance.loadStatus(domain.Active)
			if deferStart {
				// Leave started=false: the async Step 6 loop will call Start(false)
				// and hot-attach to this already-live session off the critical path.
			} else if err := instance.Start(false); err != nil {
				log.Warn("recovery start failed, keeping stopped", "session", instance.Title, "err", err)
				instance.loadStatus(domain.Stopped)
				instance.started().Store(true)
			}
		} else {
			instance.started().Store(true)
		}
	}
}

// restoreWorktreeAndDiffStats restores git worktree and diff stats via the manager
// (they cannot be set through the Instance struct literal).
func restoreWorktreeAndDiffStats(instance *Instance, data domain.InstanceData) {
	var opts []git.GitWorktreeOption
	if target := instance.executionTarget(); target.IsRemote() {
		opts = append(opts, git.WithCommandRunner(target.Runner()))
	}
	instance.gitManager.SetWorktree(git.NewGitWorktreeFromStorage(
		data.Worktree.RepoPath,
		data.Worktree.WorktreePath,
		data.Worktree.SessionName,
		data.Worktree.BranchName,
		data.Worktree.BaseCommitSHA,
		opts...,
	))
	instance.gitManager.SetDiffStats(&git.DiffStats{
		Added:   data.DiffStats.Added,
		Removed: data.DiffStats.Removed,
		Content: data.DiffStats.Content,
	})
}

// instanceFromData is the shared implementation. When deferStart is true, the
// Active-branch (and Stopped-but-tmux-alive recovery) code paths still wire the
// tmux session object (so HasSession()/TmuxAlive() report correctly) but skip
// the synchronous Start() call, leaving Instance.Started() false so the async
// Step 6 loop in BuildRuntimeDeps picks it up off the startup critical path.
func instanceFromData(data domain.InstanceData, deferStart bool) (*Instance, error) {
	return instanceFromDataWith(data, deferStart, resolveRemoteTransport)
}

// instanceFromDataWith is instanceFromData with the remote transport lookup injected, so tests
// run in parallel without touching the process-wide resolver.
func instanceFromDataWith(data domain.InstanceData, deferStart bool, resolve proccontract.RemoteTransportResolver) (*Instance, error) {
	migratedPath := migrateCorruptedPath(data)
	tags := migrateCategoryToTags(data)

	instance := func() *Instance {
		built := NewWithData(fields.Data{
			Title:               data.Title,
			UUID:                data.UUID,
			Path:                migratedPath, // the corrected path
			WorkingDir:          data.WorkingDir,
			Branch:              data.Branch,
			Status:              data.Status,
			Height:              data.Height,
			Width:               data.Width,
			CreatedAt:           data.CreatedAt,
			UpdatedAt:           data.UpdatedAt,
			Program:             data.Program,
			AutoYes:             data.AutoYes, // pre-existing bug: was never restored on load, losing auto_yes across every restart
			AutoApprove:         data.AutoApprove,
			Prompt:              data.Prompt,
			InitialPrompt:       data.InitialPrompt,
			InitialPromptSentAt: data.InitialPromptSentAt,
			Category:            data.Category,
			Note:                data.Note,
			IsExpanded:          data.IsExpanded,
			Tags:                tags, // migrated tags (includes the old category if needed)
			// Tag provenance and suppression (ADR-002).
			RuleTagProvenance:  data.RuleTagProvenance,
			SuppressedRuleTags: data.SuppressedRuleTags,
			SessionType:        data.SessionType,
			TmuxPrefix:         data.TmuxPrefix,
			TmuxTitle:          data.TmuxTitle,
			TmuxServerSocket:   data.TmuxServerSocket,
			Backend:            data.Backend,
			ReviewState: domain.ReviewState{
				LastTerminalUpdate:   data.LastTerminalUpdate,
				LastMeaningfulOutput: data.LastMeaningfulOutput,
				LastOutputSignature:  data.LastOutputSignature,
				LastAddedToQueue:     data.LastAddedToQueue,
				LastViewed:           data.LastViewed,
				LastAcknowledged:     data.LastAcknowledged,
				LastPromptDetected:   data.LastPromptDetected,
				LastPromptSignature:  data.LastPromptSignature,
				LastUserResponse:     data.LastUserResponse,
				ProcessingGraceUntil: data.ProcessingGraceUntil,
			},
			InstanceType:               domain.InstanceTypeManaged, // restored instances are always managed
			IsManaged:                  true,
			ExternalMetadata:           nil, // external instances are not persisted
			Permissions:                domain.GetManagedPermissions(),
			GitHubPRNumber:             data.GitHubPRNumber,
			GitHubPRURL:                data.GitHubPRURL,
			GitHubOwner:                data.GitHubOwner,
			GitHubRepo:                 data.GitHubRepo,
			GitHubHost:                 data.GitHubHost,
			GitHubSourceRef:            data.GitHubSourceRef,
			ClonedRepoPath:             data.ClonedRepoPath,
			GitHubIsFork:               data.GitHubIsFork,
			GitHubPRState:              data.GitHubPRState,
			GitHubPRIsDraft:            data.GitHubPRIsDraft,
			GitHubPRPriority:           data.GitHubPRPriority,
			GitHubApprovedCount:        data.GitHubApprovedCount,
			GitHubChangesReqCount:      data.GitHubChangesReqCount,
			GitHubCheckConclusion:      data.GitHubCheckConclusion,
			GitHubPRStatusTerminal:     data.GitHubPRStatusTerminal,
			LastPRStatusCheck:          data.LastPRStatusCheck,
			PRs:                        append([]domain.PRView(nil), data.PRs...),
			LegacyPRUnrepresented:      data.LegacyPRUnrepresented,
			HasPRLinks:                 data.HasPRLinks,
			MainRepoPath:               data.MainRepoPath,
			IsWorktree:                 data.IsWorktree,
			AutonomousMode:             data.AutonomousMode,
			Checkpoints:                data.Checkpoints,
			ActiveCheckpoint:           data.ActiveCheckpoint,
			ForkedFromID:               data.ForkedFromID,
			RestartedFromSessionID:     data.RestartedFromSessionID,
			HistoryFilePath:            data.HistoryFilePath,
			EverHadConversationHistory: data.EverHadConversationHistory,
			LastReviveOutcome:          domain.ReviveOutcome(data.LastReviveOutcome),
			OneShot:                    data.OneShot,
			Hidden:                     data.Hidden,
			Pinned:                     data.Pinned,
			ProjectID:                  data.ProjectID,
			LaunchCommand:              data.LaunchCommand,
			MCPServerURL:               data.MCPServerURL,
			PauseReason:                data.PauseReason,
			ExitReason:                 data.ExitReason,
			WorkflowID:                 data.WorkflowID,
			ArchivedAt:                 data.ArchivedAt,
		})
		// No exported setter for the timestamp; ToInstanceData mirrors the write.
		*built.creationProgressUpdatedAt() = data.CreationProgressUpdatedAt
		// Restored so terminal writes after a restart still match the row's fence.
		*record.CreationEpochRef(&built.rec) = data.CreationEpoch
		return built
	}()

	// Before anything builds a runner: a remote record reloaded without its target would run its
	// liveness, restore and cleanup on this machine.
	if data.RemoteName != "" {
		instance.ExecutionTarget = proccontract.NewLazyRemoteExecutionTarget(data.RemoteName, resolve)
	}

	// MIGRATION: Assign UUID to existing sessions that pre-date UUID assignment
	if instance.UUID == "" {
		instance.UUID = uuid.New().String()
	}

	// Initialize tagManager backed by the Instance.Tags slice
	instance.tagManager = tagging.NewManager(&instance.Tags)

	// Shell registry is not part of InstanceData and defaults to nil; initialize
	// it so restored instances can spawn/track shells (see shells.ShellRegistry's
	// nil-receiver-safe methods, which otherwise silently no-op).
	instance.shellState.Init()

	// Sync atomic shadow fields so lock-free readers see the correct initial values.
	instance.SyncAtomicTimestamps()

	// Initialize the process manager via the factory so selectedBackend is honored.
	// The underlying session is wired below (for Paused/Stopped/Hibernated) or
	// by initTmuxSession() when Start() is called (for Active sessions).
	// instance.Backend now persists across restarts (Epic 5.1): it's set above
	// from data.Backend, so a per-session pin (e.g. BackendTymux) survives a
	// process restart instead of silently reverting to the process-wide default.
	// Backward compatibility needs no migration code: an old sessions.json entry
	// written before this field existed has no "backend" key, which the JSON
	// decoder leaves as the Go zero value ("") on data.Backend — identical to
	// today's pre-persistence behavior, it falls through to whatever
	// NewProcessManager's process-wide default resolves to.
	// Sessions created before a per-session tymux override was configured have no
	// persisted backend; honor the override here or it is silently ignored forever.
	resolveRestoredBackend(instance, data)
	pm, err := proccontract.NewFromFactory(context.Background(), domain.BackendTmux, proccontract.ProcessManagerOptions{Backend: instance.Backend, SessionName: instance.Title, TymuxSessionID: data.TymuxSessionID})
	if err != nil {
		return nil, fmt.Errorf("session: construct process manager for restored instance %q: %w", instance.Title, err)
	}
	instance.processManager = pm

	restoreWorktreeAndDiffStats(instance, data)

	// Restore Claude session data if it exists
	if data.ClaudeSession.ConversationUUID != "" {
		claudeSessionCopy := data.ClaudeSession
		*instance.claudeSessionRef() = &claudeSessionCopy
	}
	record.RestoreClearedConversation(&instance.rec, data.ConversationClearedUUID, data.ConversationClearedAt)
	instance.piState.Restore(data.PiSession)

	// Auto-detect worktree info for migration (existing sessions without this info)
	// This populates IsWorktree, MainRepoPath, GitHubOwner, and GitHubRepo
	// The open()-based probe can block on an unreadable (e.g. TCC-protected) path, so
	// with a WorktreeEnricher registered this only reads its in-memory cache and
	// queues a background probe; see ADR-038.
	if (instance.GitHubOwner == "" || instance.GitHubRepo == "") && !instance.executionTarget().IsRemote() {
		instance.populateWorktreeInfoOnLoad()
	}

	pauseIfWorktreeMissing(instance)

	if instance.Paused() {
		instance.started().Store(true)
		instance.wireTmuxSession(proccontract.ShellLaunch(instance.Program))
	} else if instance.Status == domain.Stopped {
		restoreStoppedInstance(instance, deferStart)
	} else if instance.Status == domain.Hibernated {
		// Wire the tmux session object (for IsAlive checks at resume time)
		// but do NOT call Start — hibernated sessions resume only on explicit request.
		instance.wireTmuxSession(proccontract.ShellLaunch(instance.Program))
		instance.started().Store(true)
	} else if instance.Status == domain.Crashed {
		// Wire the tmux session object (for IsAlive checks) but do NOT call Start --
		// like Hibernated, a Crashed session resumes only on explicit request
		// (Instance.ResumeFromCrash / the ResumeCrashedSession RPC). Without this
		// branch, Crashed falls into the generic (Active) else-branch below with
		// started=false, and server/dependencies.go's Step 6 startup loop
		// unconditionally calls Start(false) on every !Started() instance --
		// silently auto-resuming every Crashed session on the very next server
		// restart, exactly what the new Crashed status is designed to prevent
		// (see session/autonomous/health.go's "must not be silently respawned" comment).
		instance.wireTmuxSession(proccontract.ShellLaunch(instance.Program))
		instance.started().Store(true)
	} else {
		// Wire the tmux session object first (mirrors the Paused/Stopped/Hibernated
		// branches above) so initTmuxSession()'s HasSession() check correctly detects
		// an already-running tmux session instead of unconditionally treating every
		// restore as a fresh launch. Without this, HasSession() is false on this
		// freshly-constructed Instance regardless of whether the real tmux session
		// is alive, so every LoadInstances() call (health checks, MCP tool handlers,
		// etc.) logs a spurious "creating session" and re-runs launch bookkeeping
		// for every Active session, even ones that were never actually down.
		instance.wireTmuxSession(proccontract.ShellLaunch(instance.Program))
		// Raw ArchivedAt read, not IsArchived(): this runs before
		// FinishInstanceConstruction publishes the first snapshot, so
		// Snapshot() is not populated yet. The instance is still
		// goroutine-local here, so the raw read is race-free.
		if instance.ArchivedAt != nil {
			// Archived means deliberately retired: never auto-start (see
			// ADR-001, superseded-rework-session-retirement). Normalize
			// Active/Creating only — the other statuses in this bucket are
			// written deliberately by archive writers that never touch status,
			// and rewriting them would destroy the failure signal irreversibly.
			if instance.Status == domain.Active || instance.Status == domain.Creating {
				instance.loadStatus(domain.Stopped)
			}
			instance.started().Store(true)
		} else if deferStart {
			// Leave started=false: the async Step 6 loop in BuildRuntimeDeps calls
			// Start(false) later, off the startup critical path. That loop already
			// hot-attaches to a live tmux session or cold-restores a dead one —
			// the same logic this branch would otherwise run synchronously here.
		} else if err := instance.Start(false); err != nil {
			return nil, err
		}
	}

	FinishInstanceConstruction(instance)
	return instance, nil
}
