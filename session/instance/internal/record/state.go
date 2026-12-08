package record

// state.go holds the session reads and the small legacy writers that touch only the data block and
// the core. They are exported methods on Record, so they promote onto Instance and keep their
// names; the writers take the instance lock and publish the snapshot in the same section, exactly
// as they did on Instance.

import (
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// IsCreating returns true if the instance is in the Creating state.
//
// Reads via Snapshot(), not r.mu.RLock() — see GetStatus's doc comment for why
// an RLock here doesn't actually synchronize with the actor's status writes.
func (r *Record) IsCreating() bool {
	return Snapshot(r).Status == domain.Creating
}

// IsActive returns true if the instance has a live AI process.
func (r *Record) IsActive() bool {
	return Snapshot(r).Status == domain.Active
}

// IsPaused returns true if the instance is paused (worktree removed, branch preserved).
func (r *Record) IsPaused() bool {
	return Snapshot(r).Status == domain.Paused
}

// IsStopped returns true if the instance is in the terminal Stopped state.
func (r *Record) IsStopped() bool {
	return Snapshot(r).Status == domain.Stopped
}

// IsHibernated returns true if the instance has been hibernated (checkpoint written, tmux killed).
func (r *Record) IsHibernated() bool {
	return Snapshot(r).Status == domain.Hibernated
}

// Paused returns true if the instance is paused.
func (r *Record) Paused() bool {
	return Snapshot(r).Status == domain.Paused
}

// Hibernated returns true if the instance is hibernated.
func (r *Record) Hibernated() bool {
	return Snapshot(r).Status == domain.Hibernated
}

// GetLifecycleStatus returns the current lifecycle status as a typed Status value.
func (r *Record) GetLifecycleStatus() domain.Status {
	return Snapshot(r).Status
}

// GetStatus returns the current lifecycle status of this instance as an int.
// This is intentionally returns int to implement the SessionAccessor interface.
//
// Reads via Snapshot(), not r.mu.RLock(): actor commands (transitionToLocked
// and friends) write r.Status directly while running inside the actor's own
// serialization, not under r.mu, and only publish the change by atomically
// storing a fresh snapshot. An RLock here doesn't synchronize with that write
// at all — caught by -race via a concurrent GetStatus() poll during Start().
// Do not call this from within a sendSyncErr/send/sendCtxValue closure (see
// Snapshot's reentrancy note).
func (r *Record) GetStatus() int {
	return int(Snapshot(r).Status)
}

// IsHotRestoreRecoverable reports whether the instance's current status is
// one RecoverFromStopped will actually reset (Stopped, PermanentlyFailed, or
// Failed) — the single source of truth for "which terminal statuses can be
// cold-recovered via RecoverFromStopped()+Start(false)". Every caller that
// needs to decide whether an instance is a RecoverFromStopped candidate
// (rather than duplicating the Stopped/PermanentlyFailed/Failed status list
// inline) must go through this method: BUG (2026-09-08) was a boot-time
// reconcile loop in server/dependencies.go that only checked Stopped,
// independently of this same status list already duplicated in
// restartForRetry (session/driver/session_driver.go) — a session that reached
// PermanentlyFailed/Failed before a restart, with its tmux session still
// alive, was left permanently stuck because the boot path's copy of the list
// silently drifted out of sync with RecoverFromStopped's actual behavior.
func (r *Record) IsHotRestoreRecoverable() bool {
	switch r.GetLifecycleStatus() {
	case domain.Stopped, domain.PermanentlyFailed, domain.Failed:
		return true
	default:
		return false
	}
}

// IsArchived reports whether the session has been archived (deliberately
// retired, e.g. by archiveItemWorkSessions when a backlog rework round is
// superseded). Archived sessions must never be auto-started, auto-revived or
// auto-retried — see ADR-001 (superseded-rework-session-retirement).
// Reads the published snapshot, not the raw r.ArchivedAt field
// (.claude/rules/instance-lock-free-reads.md).
func (r *Record) IsArchived() bool {
	return Snapshot(r).ArchivedAt != nil
}

// MarkStarted flags the instance as started without starting anything; health.go
// uses it on the throwaway copy LoadInstances builds, whose backend is already wired.
func (r *Record) MarkStarted() { r.core.started.Store(true) }

// Started returns true if the instance has been started.
func (r *Record) Started() bool {
	return r.core.started.Load()
}

func (r *Record) MarkViewed() {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	r.LastViewed = time.Now()
	r.core.snapshot.Store(BuildSnapshot(r))
}

// MarkUserResponded records that the user has responded to this session.
// Returns the timestamp that was set so callers can persist it without a second lock acquisition.
func (r *Record) MarkUserResponded() time.Time {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	r.LastUserResponse = time.Now()
	r.core.snapshot.Store(BuildSnapshot(r))
	return r.LastUserResponse
}

// MarkAcknowledged records that the user has acknowledged (dismissed) this session from the review queue.
func (r *Record) MarkAcknowledged() {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	now := time.Now()
	r.LastAcknowledged = now
	// Keep the lock-free shadow in sync so IsAcknowledgedAfterOutput() can be called safely
	// from goroutines outside the actor pattern (e.g. ReviewQueuePoller's own goroutine via
	// review_queue_determiner.go's Determine()) — same discipline as UpdateTimestamps()
	// storing lastMeaningfulOutputNs alongside LastMeaningfulOutput.
	r.StoreLastAcknowledgedNs(now.UnixNano())
	r.core.snapshot.Store(BuildSnapshot(r))
}

// MarkNeedsApproval is a no-op: NeedsApproval is no longer a lifecycle state.
// Approval state is now tracked as sub-status via the detection layer.
// Deprecated: do not call from new code.
func (r *Record) MarkNeedsApproval() error {
	return nil
}

// LastMeaningfulOutputTime returns the time of the last meaningful terminal output.
//
// Fast path: the atomic shadow (no lock), same as GetTimeSinceLastMeaningfulOutput.
// Fallback: Snapshot(), not a fresh r.mu-guarded read — r.mu doesn't synchronize
// with actor commands' direct field writes (see GetStatus's doc comment).
func (r *Record) LastMeaningfulOutputTime() time.Time {
	if ns := r.LoadLastMeaningfulOutputNs(); ns != 0 {
		return time.Unix(0, ns)
	}
	return Snapshot(r).LastMeaningfulOutput
}

// SetLastMeaningfulOutput sets the time of the last meaningful terminal output.
func (r *Record) SetLastMeaningfulOutput(t time.Time) {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	r.LastMeaningfulOutput = t
	r.core.snapshot.Store(BuildSnapshot(r))
}

// GetTimeSinceLastMeaningfulOutput returns how long ago meaningful output was recorded.
// Fast path: reads the atomic shadow (no lock) once initialised via SyncAtomicTimestamps
// or UpdateTimestamps. Fallback: Snapshot() when the atomic is zero (before first
// write, or in tests that set LastMeaningfulOutput directly) — not a fresh
// r.mu-guarded read, since r.mu doesn't synchronize with actor commands' direct
// field writes (see GetStatus's doc comment).
func (r *Record) GetTimeSinceLastMeaningfulOutput() time.Duration {
	ns := r.LoadLastMeaningfulOutputNs()
	if ns != 0 {
		return time.Since(time.Unix(0, ns))
	}
	snap := Snapshot(r)
	return snap.TimeSinceLastMeaningfulOutput(snap.CreatedAt)
}

// GetTimeSinceLastTerminalUpdate delegates to ReviewState.TimeSinceLastTerminalUpdate.
// Falls back to time since creation if no terminal output has been recorded.
// Reads via Snapshot(), not r.mu.RLock() — see GetTimeSinceLastMeaningfulOutput.
func (r *Record) GetTimeSinceLastTerminalUpdate() time.Duration {
	snap := Snapshot(r)
	return snap.TimeSinceLastTerminalUpdate(snap.CreatedAt)
}

// GetCategoryPath returns the category path as a slice of strings for nested category support
// Supports "Work/Frontend" syntax by splitting on "/" delimiter
func (r *Record) GetCategoryPath() []string {
	if r.Category == "" {
		return []string{"Uncategorized"}
	}
	// Split category by "/" for nested support (e.g., "Work/Frontend" -> ["Work", "Frontend"])
	// Limit to max 2 levels deep for simplicity
	parts := strings.Split(r.Category, "/")
	if len(parts) > 2 {
		// Truncate to first 2 levels if more than 2 levels are provided
		parts = parts[:2]
	}
	return parts
}

// GetCheckpoints returns a snapshot copy of the checkpoint list, safe for
// concurrent reads from outside the instance's lock domain.
func (r *Record) GetCheckpoints() domain.CheckpointList {
	r.core.mu.RLock()
	defer r.core.mu.RUnlock()
	cp := make(domain.CheckpointList, len(r.Checkpoints))
	copy(cp, r.Checkpoints)
	return cp
}

// GetCreatedAt returns the time this instance was created. The field is immutable after creation.
func (r *Record) GetCreatedAt() time.Time {
	return r.CreatedAt
}

// GetTitle returns the session title/name.
func (r *Record) GetTitle() string {
	return r.Title
}

// GetStableID returns a stable identifier for this instance.
// If UUID is set, returns it. Falls back to Title for backward compatibility
// with sessions that pre-date UUID assignment.
func (r *Record) GetStableID() string {
	if r.UUID != "" {
		return r.UUID
	}
	return r.Title
}

// GetProgram returns the program this instance runs (e.g. "claude", "aider").
//
// Reads via Snapshot(), not a direct r.Program field access: actor commands
// (SetProgram/SwitchProgram and friends) write r.Program directly outside
// r.mu, publishing the change only by atomically storing a fresh snapshot at
// the end of the mutation — the same reasoning as GetStatus's doc comment.
// claudectl.ClaudeController.Start reads this from a different goroutine than whatever
// last set it, so only the atomic snapshot read is synchronized with that
// write; a direct field read or an r.mu-guarded read would not be.
func (r *Record) GetProgram() string {
	return Snapshot(r).Program
}

// GetPath returns the instance's repository root path. Written under
// r.mu by setGitHubResolutionLocked once deferred GitHub URL resolution
// completes in the background, so reads must go through this lock-free
// accessor (the published atomic Snapshot) rather than the bare r.Path field.
func (r *Record) GetPath() string {
	return Snapshot(r).Path
}

// GetPermissions returns the permissions for this instance based on its type.
func (r *Record) GetPermissions() domain.InstancePermissions {
	if r.IsManaged {
		return domain.GetManagedPermissions()
	}

	// External instance - permissions depend on discovery configuration
	// For now, we'll use a conservative default (view-only)
	// TODO: This should be configurable via PTYDiscoveryConfig
	return domain.GetExternalPermissions(false)
}

// GetAltScreenActive reports whether this instance's pane was last observed
// in the alternate screen buffer. Reads via Snapshot(), not the raw field --
// see .claude/rules/instance-lock-free-reads.md.
func (r *Record) GetAltScreenActive() bool {
	return Snapshot(r).AltScreenActive
}

// GetAltScreenBootstrapped reports whether AltScreenActive reflects a
// confirmed observation (live transition or a completed
// IsAlternateScreenActiveBootstrap query) rather than its unset zero value --
// see altScreenActiveForSnapshot (server/services/wsconn/connectrpc_websocket.go),
// the one caller that needs to tell "confirmed not in alt screen" apart from
// "never checked" before deciding whether a fresh tmux query is warranted.
func (r *Record) GetAltScreenBootstrapped() bool {
	return Snapshot(r).AltScreenBootstrapped
}

// GetCreationWarning returns the one-time base-branch-divergence warning set
// by gitwt.Provision, if any, via the lock-free published
// Snapshot() rather than the bare r.CreationWarning field.
func (r *Record) GetCreationWarning() string {
	return Snapshot(r).CreationWarning
}

// GetInitialPromptSentAt reads InitialPromptSentAt via the lock-free published
// Snapshot() rather than the bare field -- see instance-lock-free-reads.md.
func (r *Record) GetInitialPromptSentAt() time.Time {
	return Snapshot(r).InitialPromptSentAt
}

// GetMCPServerURL returns the instance's last known-good MCP server URL via
// the lock-free published Snapshot() rather than the bare MCPServerURL
// field.
func (r *Record) GetMCPServerURL() string {
	return Snapshot(r).MCPServerURL
}

// HasGitHubPR reports whether a GitHub PR has been associated with this session.
// Safe for use from any goroutine.
func (r *Record) HasGitHubPR() bool {
	return Snapshot(r).GitHub.GitHubPRNumber > 0
}

// IsRateLimitEnabled returns whether rate limit auto-resume is enabled.
// Returns the persisted RateLimitAutoResume field (default: true when nil).
func (r *Record) IsRateLimitEnabled() bool {
	if r.RateLimitAutoResume == nil {
		return true
	}
	return *r.RateLimitAutoResume
}

// WorkspaceKey returns this instance's workspace identity. See domain.WorkspaceKey
// for the derivation rules.
func (r *Record) WorkspaceKey() string {
	return domain.WorkspaceKey(r.GitHubOwner, r.GitHubRepo, r.MainRepoPath, r.Path)
}

// RetrySnapshot returns a race-free copy of RetryState for wire-boundary
// conversion (server/adapters.InstanceToProto) and read-only UI consumers,
// mirroring how GitHubPRState and its siblings are read directly rather than
// through the InstanceSnapshot atomic pointer.
func (r *Record) RetrySnapshot() domain.RetryState {
	r.core.mu.RLock()
	defer r.core.mu.RUnlock()
	rs := r.RetryState
	rs.RetryHistory = append([]domain.RetryAttemptRecord(nil), r.RetryHistory...)
	return rs
}

// SetRetryProgress applies update to the retry state under the instance lock and
// republishes the snapshot, so Snapshot().Retry never lags a driver write.
func (r *Record) SetRetryProgress(update func(rs *domain.RetryState)) {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	update(&r.RetryState)
	r.core.snapshot.Store(BuildSnapshot(r))
}

// ClearNextRetryAt clears a pending retry timestamp, called after a
// successful automated restart consumes it.
func (r *Record) ClearNextRetryAt() {
	r.SetRetryProgress(func(rs *domain.RetryState) { rs.NextRetryAt = time.Time{} })
}

// LastRetryFailureReason returns the most recently recorded failure reason,
// used to build the continuation prompt at the moment a scheduled retry's
// backoff delay elapses.
func (r *Record) LastRetryFailureReason() string {
	r.core.mu.RLock()
	defer r.core.mu.RUnlock()
	return r.LastFailureReason
}

// RetryPendingElapsed reports whether a retry is currently pending
// (NextRetryAt non-zero) and, if so, whether it has already elapsed as of
// now. Locked separately from any caller-side re-evaluation so the driver
// poll loop's gate can check this without racing a concurrent RetryNow()
// call mutating RetryState from another goroutine.
func (r *Record) RetryPendingElapsed(now time.Time) (pending, elapsed bool) {
	r.core.mu.RLock()
	defer r.core.mu.RUnlock()
	if r.NextRetryAt.IsZero() {
		return false, false
	}
	return true, !now.Before(r.NextRetryAt)
}
