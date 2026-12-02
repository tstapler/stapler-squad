package instance

// retry_state.go is the Instance side of the configurable crash/stall retry policy
// (session-retry-backoff): the RetryState writers and the terminal transitions. The policy,
// backoff and decision are in session/retrypolicy. restartForRetry (session/driver) is the
// single retryInFlight-guarded choke point every restart path goes through.

import (
	"errors"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/retrypolicy"
)

// classifyFailureReason returns "tmux_exited" when the tmux session itself is
// gone (pane loss, OOM-killed tmux server, laptop sleep) or "crashed" for a
// process-exit path with the tmux session still alive. The inactivity-timeout
// call site passes "stalled" directly rather than calling this — that path is
// never ambiguous about the reason.
func ClassifyFailureReason(inst *Instance) string {
	if !inst.pm().IsAlive() {
		return "tmux_exited"
	}
	return "crashed"
}

// ErrRetryInFlight is returned by restartForRetry (and propagated by
// RetryNow) when another restart is already in progress for this instance —
// the automated backoff-expiry path and a manual "Retry now" racing each
// other, or two manual calls racing themselves.
var ErrRetryInFlight = errors.New("a retry is already in progress for this session")

// retryExhausted reports whether RetryState's attempt count has reached its
// resolved cap. The RLock is fully released on return — not deferred past
// it — so this is safe to call immediately before a handleDriverFailure call
// on the same goroutine (handleDriverFailure takes inst.mu.Lock() internally;
// a deferred RUnlock held past that call would self-deadlock).
func (i *Instance) retryExhausted() bool {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.RetryMaxAttempts > 0 && i.RetryAttempt >= i.RetryMaxAttempts
}

// SetRetryProgress applies update to the retry state under the instance lock and
// republishes the snapshot, so Snapshot().Retry never lags a driver write.
func (i *Instance) SetRetryProgress(update func(rs *domain.RetryState)) {
	i.mu.Lock()
	defer i.mu.Unlock()
	update(&i.RetryState)
	i.snapshot.Store(BuildSnapshot(i))
}

// RetrySnapshot returns a race-free copy of RetryState for wire-boundary
// conversion (server/adapters.InstanceToProto) and read-only UI consumers,
// mirroring how GitHubPRState and its siblings are read directly rather than
// through the InstanceSnapshot atomic pointer.
func (i *Instance) RetrySnapshot() domain.RetryState {
	i.mu.RLock()
	defer i.mu.RUnlock()
	rs := i.RetryState
	rs.RetryHistory = append([]domain.RetryAttemptRecord(nil), i.RetryHistory...)
	return rs
}

// RetryPendingElapsed reports whether a retry is currently pending
// (NextRetryAt non-zero) and, if so, whether it has already elapsed as of
// now. Locked separately from any caller-side re-evaluation so the driver
// poll loop's gate can check this without racing a concurrent RetryNow()
// call mutating RetryState from another goroutine.
func (i *Instance) RetryPendingElapsed(now time.Time) (pending, elapsed bool) {
	i.mu.RLock()
	defer i.mu.RUnlock()
	if i.NextRetryAt.IsZero() {
		return false, false
	}
	return true, !now.Before(i.NextRetryAt)
}

// ClearNextRetryAt clears a pending retry timestamp, called after a
// successful automated restart consumes it.
func (i *Instance) ClearNextRetryAt() {
	i.SetRetryProgress(func(rs *domain.RetryState) { rs.NextRetryAt = time.Time{} })
}

// LastRetryFailureReason returns the most recently recorded failure reason,
// used to build the continuation prompt at the moment a scheduled retry's
// backoff delay elapses.
func (i *Instance) LastRetryFailureReason() string {
	i.mu.RLock()
	defer i.mu.RUnlock()
	return i.LastFailureReason
}

// TryBeginRetry claims the single retry-in-flight slot for restartForRetry
// (session_driver.go) and returns the release func; ok is false while another
// restart holds it.
func (i *Instance) TryBeginRetry() (release func(), ok bool) {
	if !i.retryInFlight.CompareAndSwap(false, true) {
		return nil, false
	}
	return func() { i.retryInFlight.Store(false) }, true
}

// SetRetryInFlightForTest sets retryInFlight directly, for tests outside this
// package that need to simulate a concurrent restart already in progress
// (e.g. asserting RetrySession's RPC error mapping) without racing two real
// goroutines.
func (i *Instance) SetRetryInFlightForTest(v bool) {
	i.retryInFlight.Store(v)
}

// MarkPermanentlyFailedForTest forces a live instance into the terminal
// PermanentlyFailed status, for tests outside this package that need to
// simulate a session which has exhausted its automated retries (e.g.
// asserting RetrySession's manual-recovery RPC). Routes through
// markSessionPermanentlyFailed's existing locked + snapshot-republish path
// rather than a bare `inst.Status = PermanentlyFailed` field write — a plain
// field write races with CreateSession's async start pipeline, whose
// transitionToLocked call publishes Status outside inst.mu entirely (see
// GetStatus's doc comment). Callers must still wait for the instance to
// reach Active (via GetStatus/Snapshot, not this field) before calling this,
// so the pipeline's own transition has already landed.
func (i *Instance) MarkPermanentlyFailedForTest() {
	MarkSessionPermanentlyFailed(i, "test")
}

// IsRetryPending reports whether an automated restart is currently claimed
// (retryInFlight) or scheduled (NextRetryAt set) for this instance. Used by
// BacklogLifecycleListener's stale-work remediation gate (via
// BacklogService.SessionStopper) to defer to the retry policy's own recovery
// instead of racing it with an independent kill-pane-and-respawn action —
// the two mechanisms serialize through this check rather than each acting on
// the same session's process-level state unaware of the other (AC8).
func (i *Instance) IsRetryPending() bool {
	if i.retryInFlight.Load() {
		return true
	}
	i.mu.RLock()
	defer i.mu.RUnlock()
	return !i.NextRetryAt.IsZero()
}

// RetryNow resets RetryState and restarts the session immediately, bypassing
// any pending backoff delay — including from PermanentlyFailed. Backs the
// manual "Retry now" UI action and the RetrySession RPC (AC6). Re-resolves
// the retry policy fresh (rather than reusing a snapshot from a prior driver
// run) since this always starts a brand-new failure episode.
//
// Deliberately does NOT set Status = Active here: restartForRetry branches on
// GetEffectiveStatus() to decide between the RecoverFromStopped()+Start()
// cold-recovery path (Stopped/PermanentlyFailed) and the in-place Restart()
// path (everything else). Setting Status = Active before calling
// restartForRetry made GetEffectiveStatus() always read Active, so the
// cold-recovery branch was unreachable from a manual retry — even starting
// from PermanentlyFailed — while the automated backoff-expiry and
// restart-grace callers (which never pre-mutate Status) correctly took it.
// Status is set to Active only as a side effect of whichever branch
// restartForRetry actually takes (Start()'s Creating→Active transition, or
// Restart()'s own handling), mirroring the automated entry points exactly.
func (i *Instance) RetryNow(allowedPath string) error {
	if i.IsDeleted() {
		return ErrSessionDeleted
	}
	i.reopenForRevival()
	policy := retrypolicy.ResolveRetryPolicy(config.LoadConfig().RetryPolicy, i.retryPolicyOverride)

	i.SetRetryProgress(func(rs *domain.RetryState) {
		rs.ResetEpisode()
		rs.RetryMaxAttempts = policy.MaxAttempts
	})

	prompt := BuildRetryContinuationPrompt(i, "manual retry")
	return driverControl().RestartForRetry(i, allowedPath, prompt, policy, nil)
}

// RetryPolicyOverride returns the per-session retry policy override, nil when
// the session inherits the global default. It is an accessor, not a snapshot
// field, so the snapshot does not carry a config type.
func (i *Instance) RetryPolicyOverride() *config.RetryPolicyConfig {
	return i.retryPolicyOverride
}

// markSessionPermanentlyFailed transitions the session to the terminal
// PermanentlyFailed status (ADR-001), adds the existing ReviewQueue entry
// (unchanged ReasonStale), and fires a proactive notification — edge-
// triggered on the actual transition, so a later observation of an
// already-PermanentlyFailed session never re-fires either. Only RetryNow()
// re-arms the one-shot by transitioning back to Active.
func MarkSessionPermanentlyFailed(inst *Instance, reason string) {
	inst.mu.Lock()
	alreadyFailed := inst.Status == domain.PermanentlyFailed
	var snap *domain.InstanceSnapshot
	if !alreadyFailed {
		inst.loadStatus(domain.PermanentlyFailed)
		// Publish the transition to inst.snapshot (the atomic pointer
		// GetEffectiveStatus()/Snapshot() actually read) — this write, unlike
		// transitionToLocked's, doesn't route through the state machine (there
		// is no PermanentlyFailed entry in transitionIndex), so nothing else
		// republishes it. Without this, GetEffectiveStatus() kept returning
		// the instance's pre-failure status (e.g. Active) until some unrelated
		// mutator happened to rebuild the snapshot, which broke both the UI's
		// status display and restartForRetry's branch decision for a manual
		// RetryNow() on this instance.
		snap = BuildSnapshot(inst)
	}
	attempt := inst.RetryAttempt
	maxAttempts := inst.RetryMaxAttempts
	inst.mu.Unlock()

	if alreadyFailed {
		return
	}
	inst.snapshot.Store(snap)

	log.Warn("SessionDriver: session exhausted retry budget; marking permanently failed",
		"session", inst.Title, "reason", reason, "attempts", attempt, "max_attempts", maxAttempts,
	)
	MarkSessionNeedsAttention(inst, reason)

	if n := inst.GetNotifier(); n != nil {
		n.Notify(inst.UUID,
			"Session gave up after repeated failures",
			fmt.Sprintf("%s failed to recover after %d attempt(s) (last reason: %s) and will not be retried automatically. Use \"Retry now\" to try again.", inst.Title, attempt, reason),
			7,          // sessionv1.NotificationType_NOTIFICATION_TYPE_ERROR
			true, true, // urgent, important — automatic recovery gave up; a genuine dead end
		)
	}
}

// markSessionNeedsAttention adds the instance to its ReviewQueue (if any)
// so the UI surfaces it for operator intervention.
//
// BLOCK-2 fix: ReviewQueue.Add takes *ReviewItem, not (string, string).
func MarkSessionNeedsAttention(inst *Instance, reason string) {
	rq := inst.GetReviewQueue()
	if rq == nil {
		log.Warn("SessionDriver: ReviewQueue not set on instance, cannot mark NeedsAttention",
			"session", inst.Title,
		)
		return
	}
	rq.Add(&queue.ReviewItem{
		SessionID:    inst.UUID,
		SessionName:  inst.Title,
		Reason:       queue.ReasonStale, // closest existing reason: "no output for extended period"
		Priority:     queue.PriorityMedium,
		DetectedAt:   time.Now(),
		Context:      reason, // "inactivity timeout" or "unexpected exit" or "restart error: ..."
		Tags:         inst.GetTags(),
		Path:         inst.GetPath(),
		Status:       inst.GetEffectiveStatus().String(),
		LastActivity: inst.LastMeaningfulOutputTime(),
	})
}

// BuildRetryContinuationPrompt builds the continuation prompt for an automated or manual
// retry of inst; see retrypolicy.BuildRetryContinuationPrompt.
func BuildRetryContinuationPrompt(inst *Instance, reason string) string {
	return retrypolicy.BuildRetryContinuationPrompt(promptSource{inst}, reason)
}

// BuildContinuationPrompt summarizes the last assistant turn of inst's conversation log.
func BuildContinuationPrompt(inst *Instance) string {
	return retrypolicy.BuildContinuationPrompt(promptSource{inst})
}

// promptSource feeds retrypolicy the same fields, snapshot or live, as before.
type promptSource struct{ i *Instance }

func (p promptSource) Title() string           { return p.i.Snapshot().Title }
func (p promptSource) HistoryFilePath() string { return p.i.Snapshot().HistoryFilePath }
func (p promptSource) InitialPrompt() string   { return p.i.InitialPrompt }
func (p promptSource) RetryAttempt() int       { return p.i.Snapshot().Retry.RetryAttempt }
