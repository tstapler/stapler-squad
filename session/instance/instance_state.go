package instance

// instance_state.go contains Instance status/state machine methods.
// Note: InstanceStatusManager and InstanceStatusInfo are in session/statusmgr.
// This file contains the instance-level status transitions and related methods.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/sessionevents"
)

// loadStatus is the only writer of Status; it applies no state machine validation, so
// operational code transitions through transitionTo or transitionToLocked.
// Must be called with i.mu held (or before the instance is shared).
func (i *Instance) loadStatus(status domain.Status) {
	i.Status = status
	i.statusMirror().Store(int32(status) + 1)
}

// gateStatus is the status the terminal I/O gates read. It never waits on i.mu, and unlike
// Snapshot() it cannot be rolled back by a publisher that stores an older snapshot late.
func (i *Instance) gateStatus() domain.Status {
	if v := i.statusMirror().Load(); v != 0 {
		return domain.Status(v - 1)
	}
	return i.Snapshot().Status
}

// setStatus is a backward-compatibility alias for loadStatus.
// Deprecated: use loadStatus for deserialization; use transitionTo for operational transitions.
func (i *Instance) setStatus(status domain.Status) {
	i.loadStatus(status)
}

// touchUpdatedAt bumps UpdatedAt so an operational status change isn't mistaken
// for a no-op by the frontend's upsertSession reducer (sessionsSlice.ts), which
// skips an incoming Session whose UpdatedAt matches the cached copy. Must be
// called with i.mu held.
func (i *Instance) touchUpdatedAt() {
	i.UpdatedAt = time.Now()
}

// transitionTo validates and executes a state transition using the TransitionDef table.
// Must be called with i.mu held.
func (i *Instance) transitionTo(ctx context.Context, to domain.Status) error {
	def, ok := lookupTransition(i.Status, to)
	if !ok {
		return domain.ErrInvalidTransition{From: i.Status, To: to}
	}
	if def.Guard != nil {
		if err := def.Guard(ctx, i); err != nil {
			return fmt.Errorf("transition %s → %s blocked: %w", i.Status, to, err)
		}
	}
	i.loadStatus(to)
	if to == domain.Creating {
		i.creationProgressUpdatedAt = time.Now() // see transitionToLocked
	}
	i.touchUpdatedAt()
	i.touchLocked(sessionevents.SessionEventStatusChanged, i.UpdatedAt)
	// Store before calling After: After hooks may spawn goroutines that race with
	// a post-After snapshot read of the same fields.
	// Caller already holds i.mu (see doc comment above), so buildSnapshot's
	// "must be called while i.mu is held" contract is satisfied here.
	i.snapshot().Store(BuildSnapshot(i))
	if def.After != nil {
		def.After(ctx, i)
	}
	return nil
}

// liveStatus reads Status under i.mu. Actor confinement does not cover it: RecoverFromStopped
// and friends write from any goroutine, and a plain *Instance has no actor. Caller must not hold i.mu.
func (i *Instance) liveStatus() domain.Status {
	i.mu().RLock()
	defer i.mu().RUnlock()
	return i.Status
}

// ensureActiveLocked transitions to Active, treating an instance already there as success.
// Not atomic: transitionToLocked validates under RLock and writes under Lock without rechecking.
func ensureActiveLocked(s *instanceState, ctx context.Context) error {
	err := transitionToLocked(s, ctx, domain.Active)
	var invalid domain.ErrInvalidTransition
	if errors.As(err, &invalid) && invalid.From == domain.Active {
		return nil
	}
	return err
}

// transitionToLocked executes a state transition from within an actor command.
// Does NOT invoke def.After hooks; hibernate/resume side-effects are handled
// inline by hibernateProcessLocked/resumeFromHibernationLocked so that heavy
// I/O is dispatched to goroutines without blocking the actor.
// Must only be called from within sendSyncErr/send/sendCtx closures.
func transitionToLocked(s *instanceState, ctx context.Context, to domain.Status) error {
	i := s.inst
	// i.mu.RLock() around this initial read: RecoverFromStopped bypasses the
	// actor entirely (a direct i.mu.Lock()-protected write, not routed through
	// sendCtx/the mailbox), so it can genuinely run concurrently with an
	// in-flight actor command. Reading i.Status without the lock raced with
	// RecoverFromStopped's protected write under -race. See runActor's doc
	// comment in actor.go for the full explanation.
	i.mu().RLock()
	status := i.Status
	i.mu().RUnlock()
	def, ok := lookupTransition(status, to)
	if !ok {
		return domain.ErrInvalidTransition{From: status, To: to}
	}
	if def.Guard != nil {
		if err := def.Guard(ctx, i); err != nil {
			return fmt.Errorf("transition %s → %s blocked: %w", status, to, err)
		}
	}
	// The write to i.Status and the buildSnapshot read are done under the same
	// i.mu.Lock()/Unlock() critical section, not just the read alone: legacy
	// setters (MarkViewed, MarkUserResponded, MarkAcknowledged,
	// SetLastMeaningfulOutput, RecoverFromStopped) bypass the actor and mutate
	// fields directly from arbitrary caller goroutines while holding
	// i.mu.Lock(), and their own buildSnapshot() call reads i.Status as part of
	// the full-struct copy. An unlocked write here raced with those i.mu-locked
	// readers under -race even though the write itself is otherwise safely
	// confined to the actor goroutine relative to OTHER actor commands. See
	// runActor's doc comment in actor.go for the full explanation.
	i.mu().Lock()
	from := i.Status
	i.loadStatus(to)
	if to == domain.Creating {
		// Re-entering Creating (e.g. a retry) starts a new episode: without this the stale-creation
		// sweeper reads the previous attempt's old timestamp and fails the session within a minute.
		i.creationProgressUpdatedAt = time.Now()
	}
	i.touchUpdatedAt()
	snap := BuildSnapshot(i)
	i.snapshot().Store(snap)
	i.mu().Unlock()
	// Trigger side-effects inline instead of via def.After so the actor goroutine
	// doesn't block waiting for the hook to complete.
	switch (transitionKey{from, to}) {
	case transitionKey{domain.Active, domain.Hibernated}:
		hibernateProcessLocked(s, ctx)
	case transitionKey{domain.Hibernated, domain.Active}:
		resumeFromHibernationLocked(s, ctx)
	case transitionKey{domain.Crashed, domain.Active}:
		resumeFromCrashLocked(s, ctx)
	}
	return nil
}

// approveLocked transitions the instance to Active from within an actor command.
func approveLocked(s *instanceState) error {
	if err := transitionToLocked(s, context.Background(), domain.Active); err != nil {
		return fmt.Errorf("approve: %w", err)
	}
	return nil
}

// denyLocked transitions the instance to Paused from within an actor command.
func denyLocked(s *instanceState) error {
	if err := transitionToLocked(s, context.Background(), domain.Paused); err != nil {
		return fmt.Errorf("deny: %w", err)
	}
	return nil
}

// IsCreating returns true if the instance is in the Creating state.
//
// Reads via Snapshot(), not i.mu.RLock() — see GetStatus's doc comment for why
// an RLock here doesn't actually synchronize with the actor's status writes.
func (i *Instance) IsCreating() bool {
	return i.Snapshot().Status == domain.Creating
}

// IsActive returns true if the instance has a live AI process.
func (i *Instance) IsActive() bool {
	return i.Snapshot().Status == domain.Active
}

// IsPaused returns true if the instance is paused (worktree removed, branch preserved).
func (i *Instance) IsPaused() bool {
	return i.Snapshot().Status == domain.Paused
}

// IsStopped returns true if the instance is in the terminal Stopped state.
func (i *Instance) IsStopped() bool {
	return i.Snapshot().Status == domain.Stopped
}

// IsHibernated returns true if the instance has been hibernated (checkpoint written, tmux killed).
func (i *Instance) IsHibernated() bool {
	return i.Snapshot().Status == domain.Hibernated
}

// GetLifecycleStatus returns the current lifecycle status as a typed Status value.
func (i *Instance) GetLifecycleStatus() domain.Status {
	return i.Snapshot().Status
}

// FailureReason returns the human-readable reason the async creation pipeline
// failed. Meaningful only when GetLifecycleStatus() == Failed; empty otherwise.
// Read-only: there is no public setter (see failureReason's doc comment in
// instance.go for why).
func (i *Instance) FailureReason() string {
	reason, _ := sendSyncValue(i, func(s *instanceState) (string, error) {
		s.inst.mu().Lock()
		defer s.inst.mu().Unlock()
		return s.inst.failureReason, nil
	})
	return reason
}

// StatusAndFailureReason returns Status and FailureReason captured together in
// one actor round-trip. Unlike calling GetLifecycleStatus() (a lock-free read
// off the published snapshot) followed by a separate FailureReason() call (a
// second, independent actor round-trip), this guarantees the pair cannot
// straddle an intervening write (e.g. TryStartRetry resetting Status to
// Creating between the two reads while leaving the prior attempt's
// failureReason in place until TryForceStatusIfEpoch's next closure clears
// it). Used by AwaitCreationTerminal (server/services/sessioncreate/await.go)
// to build its CreationOutcome snapshot atomically.
func (i *Instance) StatusAndFailureReason() (status domain.Status, failureReason string) {
	type statusAndReason struct {
		status domain.Status
		reason string
	}
	pair, _ := sendSyncValue(i, func(s *instanceState) (statusAndReason, error) {
		s.inst.mu().Lock()
		defer s.inst.mu().Unlock()
		return statusAndReason{s.inst.Status, s.inst.failureReason}, nil
	})
	return pair.status, pair.reason
}

// CreationProgressUpdatedAt returns when CreationProgress was last set. Used by
// the Stale-Creation Sweeper (Epic 4.1) to judge a Creating instance's actual
// progress rather than only its Creating-onset time.
func (i *Instance) CreationProgressUpdatedAt() time.Time {
	t, _ := sendSyncValue(i, func(s *instanceState) (time.Time, error) {
		s.inst.mu().Lock()
		defer s.inst.mu().Unlock()
		return s.inst.creationProgressUpdatedAt, nil
	})
	return t
}

// GetCategoryPath returns the category path as a slice of strings for nested category support
// Supports "Work/Frontend" syntax by splitting on "/" delimiter
func (i *Instance) GetCategoryPath() []string {
	if i.Category == "" {
		return []string{"Uncategorized"}
	}
	// Split category by "/" for nested support (e.g., "Work/Frontend" -> ["Work", "Frontend"])
	// Limit to max 2 levels deep for simplicity
	parts := strings.Split(i.Category, "/")
	if len(parts) > 2 {
		// Truncate to first 2 levels if more than 2 levels are provided
		parts = parts[:2]
	}
	return parts
}

// AcquireTerminalView inhibits automatic hibernation until the returned cleanup runs.
func (i *Instance) AcquireTerminalView() (func(), error) {
	for {
		viewers := i.terminalViewers.Load()
		if viewers < 0 {
			return nil, fmt.Errorf("session is being automatically hibernated; reconnect to resume")
		}
		if i.terminalViewers.CompareAndSwap(viewers, viewers+1) {
			break
		}
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			// Publish the idle baseline before making the session eligible again.
			i.terminalViewClosedAt.Store(time.Now().UnixNano())
			i.terminalViewers.Add(-1)
		})
	}, nil
}

// HasTerminalViewers reports whether any terminal transport is attached.
func (i *Instance) HasTerminalViewers() bool {
	return i.terminalViewers.Load() > 0
}

// TransitionToActiveIf moves the instance to Active on its actor if its status is
// still from, and returns the transition error (nil when the status had already
// changed or the actor call timed out). The review queue poller's reconciler uses
// it to revive Stopped/Hibernated/Crashed sessions whose tmux session is alive.
func (i *Instance) TransitionToActiveIf(ctx context.Context, from domain.Status) error {
	return i.transitionIf(ctx, from, domain.Active, false)
}

// TransitionToStoppedIfActiveOrLoad is TransitionToActiveIf's counterpart for a
// managed session whose tmux session vanished: Active -> Stopped, falling back to
// loading Stopped directly when the transition is refused, as the reconciler did inline.
func (i *Instance) TransitionToStoppedIfActiveOrLoad(ctx context.Context) error {
	return i.transitionIf(ctx, domain.Active, domain.Stopped, true)
}

// transitionIf runs on the actor, so the snapshot is stale inside the closure and the
// status is read under i.mu.RLock, the same read transitionToLocked does.
func (i *Instance) transitionIf(ctx context.Context, from, to domain.Status, loadOnError bool) error {
	type result struct{ err error }
	res, _ := sendCtxValue(ctx, i, func(s *instanceState) (result, error) {
		if s.inst.liveStatus() != from {
			return result{}, nil
		}
		err := transitionToLocked(s, context.Background(), to)
		if err != nil && loadOnError {
			s.inst.mu().Lock()
			s.inst.loadStatus(to)
			s.inst.touchUpdatedAt()
			s.inst.snapshot().Store(BuildSnapshot(s.inst))
			s.inst.mu().Unlock()
		}
		return result{err}, nil
	})
	return res.err
}

// HibernationIdleDuration is how long the instance has been idle (no meaningful output and no
// terminal viewer), for the hibernation sweeper outside the Instance package.
func (i *Instance) HibernationIdleDuration() time.Duration {
	idle := i.TimeSinceLastMeaningfulOutput(i.Snapshot().CreatedAt)
	if closedAt := i.terminalViewClosedAt.Load(); closedAt != 0 {
		if sinceClose := time.Since(time.Unix(0, closedAt)); sinceClose < idle {
			idle = sinceClose
		}
	}
	return idle
}

// HibernationEligible reports whether the session has been idle at least threshold and is not
// visibly working. The idle clock is fed by the poller's cached captures and can lag a busy
// session, so a passing check is re-verified against a fresh pane capture before it counts.
func (i *Instance) HibernationEligible(threshold time.Duration) bool {
	switch i.GetDetectedStatus() {
	case detection.StatusExecuting, detection.StatusProcessing, detection.StatusCompacting:
		return false
	}
	if i.HibernationIdleDuration() < threshold {
		return false
	}
	if content, err := i.Preview(); err == nil && content != "" {
		i.UpdateTerminalTimestamps(content, false)
		// A no-op sync command queued behind the fire-and-forget update guarantees it has applied.
		_ = i.sendSyncErr(func(*instanceState) error { return nil })
	}
	return i.HibernationIdleDuration() >= threshold
}

// HibernateAutomatically hibernates an idle instance with no viewers, for the hibernation
// sweeper outside the Instance package.
func (i *Instance) HibernateAutomatically(ctx context.Context, reason string) error {
	if !i.terminalViewers.CompareAndSwap(0, -1) {
		return nil
	}
	i.SetHibernateReason(reason)
	if err := i.Hibernate(ctx); err != nil {
		i.terminalViewers.Store(0)
		return err
	}
	go func() {
		i.hibernateTeardownWG.Wait()
		i.terminalViewers.Store(0)
	}()
	return nil
}

func (i *Instance) MarkViewed() {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.LastViewed = time.Now()
	i.snapshot().Store(BuildSnapshot(i))
}

// MarkUserResponded records that the user has responded to this session.
// Returns the timestamp that was set so callers can persist it without a second lock acquisition.
func (i *Instance) MarkUserResponded() time.Time {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.LastUserResponse = time.Now()
	i.snapshot().Store(BuildSnapshot(i))
	return i.LastUserResponse
}

// MarkAcknowledged records that the user has acknowledged (dismissed) this session from the review queue.
func (i *Instance) MarkAcknowledged() {
	i.mu().Lock()
	defer i.mu().Unlock()
	now := time.Now()
	i.LastAcknowledged = now
	// Keep the lock-free shadow in sync so IsAcknowledgedAfterOutput() can be called safely
	// from goroutines outside the actor pattern (e.g. ReviewQueuePoller's own goroutine via
	// review_queue_determiner.go's Determine()) — same discipline as UpdateTimestamps()
	// storing lastMeaningfulOutputNs alongside LastMeaningfulOutput.
	i.StoreLastAcknowledgedNs(now.UnixNano())
	i.snapshot().Store(BuildSnapshot(i))
}

// MarkNeedsApproval is a no-op: NeedsApproval is no longer a lifecycle state.
// Approval state is now tracked as sub-status via the detection layer.
// Deprecated: do not call from new code.
func (i *Instance) MarkNeedsApproval() error {
	return nil
}

// LastMeaningfulOutputTime returns the time of the last meaningful terminal output.
//
// Fast path: the atomic shadow (no lock), same as GetTimeSinceLastMeaningfulOutput.
// Fallback: Snapshot(), not a fresh i.mu-guarded read — i.mu doesn't synchronize
// with actor commands' direct field writes (see GetStatus's doc comment).
func (i *Instance) LastMeaningfulOutputTime() time.Time {
	if ns := i.LoadLastMeaningfulOutputNs(); ns != 0 {
		return time.Unix(0, ns)
	}
	return i.Snapshot().LastMeaningfulOutput
}

// SetLastMeaningfulOutput sets the time of the last meaningful terminal output.
func (i *Instance) SetLastMeaningfulOutput(t time.Time) {
	i.mu().Lock()
	defer i.mu().Unlock()
	i.LastMeaningfulOutput = t
	i.snapshot().Store(BuildSnapshot(i))
}

// GetEffectiveStatus returns the most accurate status for this instance,
// combining the lifecycle status with real-time terminal detection when available.
// Unlike Status (which only reflects lifecycle transitions), this consults the
// claudectl.ClaudeController's detected terminal state to surface NeedsApproval, Idle, etc.
func (i *Instance) GetEffectiveStatus() domain.Status {
	mgr := i.GetStatusManager()
	if mgr == nil {
		return i.Snapshot().Status
	}
	statusInfo := mgr.GetStatus(i)
	if !statusInfo.IsControllerActive || statusInfo.ClaudeStatus == 0 { // 0 = StatusUnknown
		return i.Snapshot().Status
	}
	return StatusFromDetected(statusInfo.ClaudeStatus)
}

// GetStatus returns the current lifecycle status of this instance as an int.
// This is intentionally returns int to implement the SessionAccessor interface.
//
// Reads via Snapshot(), not i.mu.RLock(): actor commands (transitionToLocked
// and friends) write i.Status directly while running inside the actor's own
// serialization, not under i.mu, and only publish the change by atomically
// storing a fresh snapshot. An RLock here doesn't synchronize with that write
// at all — caught by -race via a concurrent GetStatus() poll during Start().
// Do not call this from within a sendSyncErr/send/sendCtx closure (see
// Snapshot's reentrancy note).
func (i *Instance) GetStatus() int {
	return int(i.Snapshot().Status)
}

// GetDetectedStatus returns the raw DetectedStatus from the terminal detection layer.
// Returns detection.StatusUnknown when no controller is active or no status has been detected.
// Use this for sub-status display; do not use for lifecycle decisions.
func (i *Instance) GetDetectedStatus() detection.DetectedStatus {
	mgr := i.GetStatusManager()
	if mgr == nil {
		return detection.StatusUnknown
	}
	statusInfo := mgr.GetStatus(i)
	if !statusInfo.IsControllerActive {
		return detection.StatusUnknown
	}
	return statusInfo.ClaudeStatus
}

// GetDetectedStatusInfo returns both the raw DetectedStatus and whether a
// status controller (claudectl.ClaudeController or PiStatusSource) is actually active
// for this instance. GetDetectedStatus alone can't distinguish "a controller
// is active and genuinely reported StatusUnknown" from "no controller is
// active at all" -- both collapse to the same StatusUnknown value, which
// callers like AppScrollGate need told apart before treating StatusUnknown
// as safe.
func (i *Instance) GetDetectedStatusInfo() (status detection.DetectedStatus, controllerActive bool) {
	mgr := i.GetStatusManager()
	if mgr == nil {
		return detection.StatusUnknown, false
	}
	statusInfo := mgr.GetStatus(i)
	if !statusInfo.IsControllerActive {
		return detection.StatusUnknown, false
	}
	return statusInfo.ClaudeStatus, true
}

// GetDetectedContext returns the human-readable context string from the terminal detection layer.
// Returns an empty string when no controller is active or no context is available.
func (i *Instance) GetDetectedContext() string {
	mgr := i.GetStatusManager()
	if mgr == nil {
		return ""
	}
	statusInfo := mgr.GetStatus(i)
	if !statusInfo.IsControllerActive {
		return ""
	}
	return statusInfo.StatusContext
}

// Approve transitions the instance to Active (approval granted).
// Returns an error if the current state does not allow this transition.
func (i *Instance) Approve() error {
	return i.sendSyncErr(func(s *instanceState) error { return approveLocked(s) })
}

// Deny transitions the instance to Paused (approval denied).
// Returns an error if the current state does not allow this transition.
func (i *Instance) Deny() error {
	return i.sendSyncErr(func(s *instanceState) error { return denyLocked(s) })
}

// Paused returns true if the instance is paused.
func (i *Instance) Paused() bool {
	return i.Snapshot().Status == domain.Paused
}

// Hibernated returns true if the instance is hibernated.
func (i *Instance) Hibernated() bool {
	return i.Snapshot().Status == domain.Hibernated
}

// MarkStarted flags the instance as started without starting anything; health.go
// uses it on the throwaway copy LoadInstances builds, whose backend is already wired.
func (i *Instance) MarkStarted() { i.started().Store(true) }

// Started returns true if the instance has been started.
func (i *Instance) Started() bool {
	return i.started().Load()
}

// MarkStartedIfTmuxAlive flips started to true outside the normal
// Start()/Resume()/Restart() actor flow, for a caller that has already
// confirmed the underlying tmux session is alive AND has a genuine PTY
// attached (e.g. streamViaHub's DoesSessionExistNoCache + GetPTY check).
// Instance.Start() never running for an instance — a panicking sibling in
// the boot-time restart loop, a HotRestore error, or a slow multi-second
// stagger — otherwise wedges started at false forever: every capture/resize
// call on the hub streaming path checks Started() directly and returns
// streamhub.ErrSessionNotStarted on every single frame, indefinitely, even
// though the session the viewer is looking at is fully functional.
//
// Routes through the actor mailbox (sendSyncErr), so it fully serializes
// with any Start()/Resume()/Restart() actor command already in flight on
// this instance: runActor drains the mailbox on a single goroutine, so this
// command can only run strictly before or strictly after a concurrent
// Start() — never interleaved with it. If Start() is still mid-flight when
// this is called, this call blocks until Start() finishes (success or
// failure) and only then inspects Started()/Status, so it can never stomp on
// a Start() that is still running or that already completed successfully.
//
// Only proceeds from Status Creating (the state a Start() that panicked or
// errored mid-flight leaves the instance in) or Active (already active,
// just missing the started flag); every other status — Paused, Stopped,
// PermanentlyFailed, Hibernated, Crashed, Failed — is left completely
// untouched. Those either mean the instance was deliberately taken out of
// service (silently overriding that to "started" would hide a real
// stop/pause/failure) or have transition side effects (process
// resume/relaunch in transitionDefs' After hooks) that assume a deliberate
// Resume()/RetryNow() call, not a passive "tmux happens to still be alive"
// observation.
//
// Mirrors startLocked's Status transition, snapshot publish, and
// EventStarted firing (so backlog lifecycle / notification listeners still
// see this instance start — see backlog_lifecycle.go's onSessionStarted) to
// keep the Started()+Status invariant consistent the same way startLocked
// does. Deliberately skips VNC/CDP bring-up, unlike startLocked: those are
// for a session's initial launch, and here tmux and the agent process are
// already confirmed running, so starting a second VNC/CDP server would be
// redundant, not corrective. This is a known, accepted narrower limitation
// than the endless-retry bug this self-heal fixes: a session whose VNC/CDP
// setup was also skipped by that same failure will not get it retroactively.
func (i *Instance) MarkStartedIfTmuxAlive() {
	// Bounded: a boot Start() ahead of us in the mailbox must not park a WebSocket goroutine forever.
	ctx, cancel := context.WithTimeout(context.Background(), markStartedMailboxTimeout)
	defer cancel()
	marked, err := sendCtxValue(ctx, i, func(s *instanceState) (bool, error) {
		return markStartedIfTmuxAliveLocked(s), nil
	})
	if err != nil {
		// The closure may not have run; log so a stale Started()==false is explainable.
		log.Warn("MarkStartedIfTmuxAlive: actor call failed, self-heal did not run", "session", i.Title, "err", err)
		return
	}
	if marked {
		i.wireLazilyRestoredInstance()
	}
}

// markStartedMailboxTimeout bounds MarkStartedIfTmuxAlive's wait on the actor mailbox.
const markStartedMailboxTimeout = 10 * time.Second

// wireLazilyRestoredInstance does what startLocked would have done for an instance that was
// marked started without Start() running: startLocked is the only place that registers the exit
// callback, and the controller needs started==true. Runs outside the actor (StartController
// takes i.mu itself).
func (i *Instance) wireLazilyRestoredInstance() {
	i.pm().ResetExitOnce()
	i.pm().SetOnExitCallback(instanceOnExitCallback(i))
	if err := i.StartController(); err != nil {
		log.Warn("MarkStartedIfTmuxAlive: failed to start controller", "session", i.Title, "err", err)
	}
}

// markStartedIfTmuxAliveLocked is MarkStartedIfTmuxAlive's actor-safe body.
// Called only from within an actor closure; reports whether this call flipped started.
func markStartedIfTmuxAliveLocked(s *instanceState) (marked bool) {
	i := s.inst
	i.mu().Lock()
	if i.started().Load() {
		// A concurrent Start() (or an earlier self-heal call already
		// serialized ahead of this one via the actor mailbox) already got
		// here first — nothing to do.
		i.mu().Unlock()
		return false
	}
	switch i.Status {
	case domain.Creating:
		if err := i.transitionTo(context.Background(), domain.Active); err != nil {
			// Shouldn't happen: Creating -> Active is always a valid edge
			// (state_machine.go's transitionDefs). Bail without flipping
			// started if it somehow fails anyway — setting started=true with
			// an inconsistent Status is exactly the invariant violation this
			// method exists to avoid.
			i.mu().Unlock()
			log.Warn("MarkStartedIfTmuxAlive: Creating -> Active transition failed, not self-healing", "session", i.Title, "err", err)
			return false
		}
	case domain.Active:
		// Already Active; only the started flag is missing.
	default:
		// Paused/Stopped/PermanentlyFailed/Hibernated/Crashed/Failed: leave
		// untouched, see doc comment above.
		i.mu().Unlock()
		return false
	}
	i.started().Store(true)
	i.snapshot().Store(BuildSnapshot(i))
	i.mu().Unlock()
	i.FireLifecycleEvent(domain.EventStarted, "streamhub-self-heal-tmux-alive")
	return true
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
// restartForRetry (retry_state.go) — a session that reached
// PermanentlyFailed/Failed before a restart, with its tmux session still
// alive, was left permanently stuck because the boot path's copy of the list
// silently drifted out of sync with RecoverFromStopped's actual behavior.
func (i *Instance) IsHotRestoreRecoverable() bool {
	switch i.GetLifecycleStatus() {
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
// Reads the published snapshot, not the raw i.ArchivedAt field
// (.claude/rules/instance-lock-free-reads.md).
func (i *Instance) IsArchived() bool {
	return i.Snapshot().ArchivedAt != nil
}

// RecoverFromStopped resets a stale Stopped, PermanentlyFailed, or Failed
// status to Creating so the instance can be hot-restored via Start(false).
// Stopped/PermanentlyFailed have no registered edge to Creating, so this
// bypasses the state machine intentionally; Failed does have one
// (state_machine.go's Failed→Creating, "the retry path") but is included
// here too so every RetryNow-reachable status shares one recovery path.
// Deprecated: prefer transitionTo(ctx, Active) on the Stopped→Active path.
//
// The status set checked here MUST match IsHotRestoreRecoverable's switch —
// that method exists so callers never need their own copy of this list.
func (i *Instance) RecoverFromStopped() {
	if i.IsDeleted() {
		return // a record on its way out is never revived (see MarkDeleted)
	}
	i.reopenForRevival()
	i.mu().Lock()
	defer i.mu().Unlock()
	if i.Status == domain.Stopped || i.Status == domain.PermanentlyFailed || i.Status == domain.Failed {
		i.loadStatus(domain.Creating)
		// A new Creating episode starts now; the stale-creation sweeper measures from this.
		i.creationProgressUpdatedAt = time.Now()
		i.touchUpdatedAt()
		i.started().Store(false)
		i.snapshot().Store(BuildSnapshot(i))
	}
}

// ForceStatus sets the instance status directly without state machine validation.
// Only call from error recovery paths where the normal transition would itself fail
// (e.g. the async-creation goroutine cannot cleanly call Stop() because the session
// was never fully started). Callers must hold no locks.
//
// Routes through the actor mailbox (sendCtx) rather than taking i.mu directly:
// ForceStatus is invoked from ad hoc goroutines outside the actor (e.g. the async
// CreateSession goroutine in SessionService), not from inside an actor command.
// Funneling through sendCtx serializes this write with the actor's command loop
// when the instance is actor-owned (LiveInstance), and falls back to running
// synchronously in-place when it isn't (e.g. tests constructing a bare *Instance).
//
// The write (loadStatus) and the buildSnapshot read are done under the SAME
// i.mu.Lock()/Unlock() critical section (not lock-write-then-unlock-then-read,
// which is what this used to do). buildSnapshot reads every mutable field,
// including ones mutated directly under i.mu by legacy setters (MarkViewed,
// SetLastMeaningfulOutput, MarkUserResponded, MarkAcknowledged,
// RecoverFromStopped) that bypass the actor entirely and run on arbitrary
// caller goroutines. Calling buildSnapshot() after releasing the lock left a
// window where one of those setters could mutate fields concurrently with
// this unguarded read — caught by -race via a concurrent MarkViewed()/
// ForceStatus() pairing during CreateSession. See runActor's doc comment in
// actor.go for the matching fix on the read side.
func (i *Instance) ForceStatus(s domain.Status) {
	_ = i.sendCtx(context.Background(), func(_ *instanceState) {
		i.mu().Lock()
		i.loadStatus(s)
		i.touchUpdatedAt()
		snap := BuildSnapshot(i)
		i.snapshot().Store(snap)
		i.mu().Unlock()
	})
}
