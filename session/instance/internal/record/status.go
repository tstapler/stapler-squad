package record

// status.go holds the status primitives and the fencing of the async creation pipeline
// (ADR-002): the creation epoch, the failure reason and the pipeline's cancel function. None of
// the three fenced values is in InstanceSnapshot, but they still need the instance lock:
// DeleteSession and CancelSessionCreation can reach an instance with no actor, where a command
// runs on the caller's own goroutine with nothing else serialising it (found by -race).

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// LoadStatus is the only writer of Status; it applies no state machine validation, so
// operational code goes through Instance's transitions. Must be called with the instance lock held
// (or before the instance is shared).
func LoadStatus(r *Record, status domain.Status) {
	r.Status = status
	r.core.statusMirror.Store(int32(status) + 1)
}

// TouchUpdatedAt bumps UpdatedAt so an operational status change isn't mistaken
// for a no-op by the frontend's upsertSession reducer (sessionsSlice.ts), which
// skips an incoming Session whose UpdatedAt matches the cached copy. Must be
// called with the instance lock held.
func TouchUpdatedAt(r *Record) { r.UpdatedAt = time.Now() }

// LiveStatus reads Status under the instance lock. Actor confinement does not cover it:
// RecoverFromStopped and friends write from any goroutine, and a plain *Instance has no actor.
// The caller must not hold the lock.
func LiveStatus(r *Record) domain.Status {
	r.core.mu.RLock()
	defer r.core.mu.RUnlock()
	return r.Status
}

// ForceStatus sets the status directly without state machine validation. Only call it from error
// recovery paths where the normal transition would itself fail (e.g. the async-creation goroutine
// cannot cleanly call Stop() because the session was never fully started). Callers must hold no
// locks. It goes through the actor so it serializes with the command loop.
func (r *Record) ForceStatus(s domain.Status) {
	_ = r.write(func(r *Record) {
		LoadStatus(r, s)
		TouchUpdatedAt(r)
	})
}

// SetCreationProgress sets the human-readable creation progress message.
func (r *Record) SetCreationProgress(msg string) {
	_ = r.exec(func(r *Record) error {
		r.setCreationProgress(msg)
		return nil
	})
}

// setCreationProgress bumps the timestamp in the same lock section as the text, so
// CreationProgressUpdatedAt always reflects the most recent message. CreationProgress is not in
// InstanceSnapshot (the event bus reads the live field), so nothing is published here.
func (r *Record) setCreationProgress(msg string) {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	r.CreationProgress = msg
	r.core.creationProgressUpdatedAt = time.Now()
}

// CreationProgressUpdatedAt returns when CreationProgress was last set. Used by
// the Stale-Creation Sweeper (Epic 4.1) to judge a Creating instance's actual
// progress rather than only its Creating-onset time.
func (r *Record) CreationProgressUpdatedAt() time.Time {
	return ask(r, func(r *Record) time.Time {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		return r.core.creationProgressUpdatedAt
	})
}

// FailureReason returns the human-readable reason the async creation pipeline
// failed. Meaningful only when GetLifecycleStatus() == Failed; empty otherwise.
// There is no setter: TryForceStatusIfEpoch is the only writer.
func (r *Record) FailureReason() string {
	_, reason := r.StatusAndFailureReason()
	return reason
}

// StatusAndFailureReason returns Status and FailureReason captured together in
// one actor round-trip, so the pair cannot straddle an intervening write (e.g.
// TryStartRetry resetting Status to Creating while the prior attempt's reason is
// still in place). Used by AwaitCreationTerminal (server/services/sessioncreate/await.go).
func (r *Record) StatusAndFailureReason() (status domain.Status, failureReason string) {
	type statusAndReason struct {
		status domain.Status
		reason string
	}
	pair := ask(r, func(r *Record) statusAndReason {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		return statusAndReason{r.Status, r.core.failureReason}
	})
	return pair.status, pair.reason
}

// CreationEpochRef returns r's creation epoch for unsynchronized access: restoring it from storage
// before the instance is shared.
func CreationEpochRef(r *Record) *uint64 { return &r.core.creationEpoch }

// bumpCreationEpoch increments the epoch under the lock and returns the new value.
func (r *Record) bumpCreationEpoch() uint64 {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	r.core.creationEpoch++
	return r.core.creationEpoch
}

// BumpCreationEpoch increments the creation epoch on the actor and returns the new value. The
// Cancel RPC calls it as its own command (not inline with a status read) to get the ordering
// TryForceStatusIfEpoch relies on.
func (r *Record) BumpCreationEpoch() uint64 {
	return ask(r, func(r *Record) uint64 { return r.bumpCreationEpoch() })
}

// CreationEpoch returns the current fencing epoch for the async creation pipeline.
func (r *Record) CreationEpoch() uint64 {
	return ask(r, func(r *Record) uint64 {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		return r.core.creationEpoch
	})
}

// TryForceStatusIfEpoch is the one atomic terminal-write primitive (ADR-002): it applies a forced
// status and failure reason in a single actor command, gated on the caller presenting the epoch it
// captured before starting background work. If the epoch has moved (a cancel or retry raced
// ahead), nothing is written and it returns false.
//
// The epoch alone does not pick one winner: the live pipeline and the Stale-Creation Sweeper can
// hold the same current epoch. So it also requires Status == Creating, or Status already equal to
// the caller's target: startLocked transitions to Active on its own before the pipeline's success
// write arrives, and that bare success must not be dropped. Racers with different targets still
// get exactly one winner.
func (r *Record) TryForceStatusIfEpoch(capturedEpoch uint64, status domain.Status, failureReason string) bool {
	return ask(r, func(r *Record) bool {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		if r.core.creationEpoch != capturedEpoch || (r.Status != domain.Creating && r.Status != status) {
			return false
		}
		r.core.failureReason = failureReason
		LoadStatus(r, status)
		TouchUpdatedAt(r)
		r.core.snapshot.Store(BuildSnapshot(r))
		return true
	})
}

// TryStartRetry is the one atomic primitive for starting a retry (ADR-002 addendum): unless
// Status == Failed when the command runs on the actor it does nothing; otherwise it bumps the
// epoch, resets Status to Creating with empty creation progress, and returns (newEpoch, true), so
// two concurrent retry clicks never share an epoch. The progress reset also bumps
// CreationProgressUpdatedAt, or the stale-creation sweeper would fail the retry at once.
func (r *Record) TryStartRetry() (newEpoch uint64, started bool) {
	type retry struct {
		epoch   uint64
		started bool
	}
	res := ask(r, func(r *Record) retry {
		if LiveStatus(r) != domain.Failed {
			return retry{}
		}
		epoch := r.bumpCreationEpoch()
		r.locked(func(r *Record) {
			LoadStatus(r, domain.Creating)
			TouchUpdatedAt(r)
		})
		r.setCreationProgress("")
		return retry{epoch, true}
	})
	return res.epoch, res.started
}

// SetCreationCancelFunc stores the CancelFunc of this instance's Background Resolution Context at
// pipeline-spawn time (a retry stores its fresh one), for the Cancel RPC.
func (r *Record) SetCreationCancelFunc(cancel context.CancelFunc) {
	_ = r.exec(func(r *Record) error {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		r.core.creationCancelFunc = cancel
		return nil
	})
}

// CreationCancelFunc returns the stored CancelFunc, or nil if no pipeline was spawned in this
// process (e.g. loaded from storage); the Cancel RPC must guard against nil.
func (r *Record) CreationCancelFunc() context.CancelFunc {
	return ask(r, func(r *Record) context.CancelFunc {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		return r.core.creationCancelFunc
	})
}

// MarkPermanentlyFailed moves the session to the terminal PermanentlyFailed status (ADR-001)
// unless it is already there, and reports that and the retry counters. There is no
// PermanentlyFailed edge in the state machine, so it publishes the snapshot itself.
func MarkPermanentlyFailed(r *Record) (alreadyFailed bool, attempt, maxAttempts int) {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	alreadyFailed = r.Status == domain.PermanentlyFailed
	if !alreadyFailed {
		LoadStatus(r, domain.PermanentlyFailed)
		r.core.snapshot.Store(BuildSnapshot(r))
	}
	return alreadyFailed, r.RetryAttempt, r.RetryMaxAttempts
}
