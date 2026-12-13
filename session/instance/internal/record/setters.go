package record

// setters.go holds the actor-routed field writers. Each one takes the instance lock around its
// field writes AND the BuildSnapshot call AND the snapshot Store, in one critical section: storing
// after Unlock lets an older snapshot overwrite a newer writer's.
//
// Actor confinement alone is not enough: a handful of legacy writers (MarkViewed,
// MarkUserResponded, MarkAcknowledged, SetLastMeaningfulOutput and Instance.RecoverFromStopped)
// mutate fields from arbitrary goroutines under the lock, bypassing the actor, and BuildSnapshot
// reads every mutable field in one pass (caught by -race; see Attach).
//
// Files outside session/instance must write only through these and Instance's other setters; the
// CI guard `make actor-field-guard` enforces that.

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
)

// exec runs fn on r's actor (inline without one) and returns fn's error, or the actor's when it is
// gone, in which case fn may not have run.
func (r *Record) exec(fn func(*Record) error) error {
	_, err := Do(context.Background(), r, func() (struct{}, error) { return struct{}{}, fn(r) })
	return err
}

// ask runs fn on r's actor (inline without one) and returns its result, the zero value when the
// actor is gone. A command writes through its parameter: the captured-write gate rejects writes to
// anything declared outside it.
func ask[T any](r *Record, fn func(*Record) T) T {
	v, _ := Do(context.Background(), r, func() (T, error) { return fn(r), nil })
	return v
}

// locked applies set and publishes the snapshot in one lock section.
func (r *Record) locked(set func(*Record)) {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	set(r)
	r.core.snapshot.Store(BuildSnapshot(r))
}

// write is locked, run on r's actor.
func (r *Record) write(set func(*Record)) error {
	return r.exec(func(r *Record) error {
		r.locked(set)
		return nil
	})
}

// SetMCPServerURL sets the MCP server URL on this instance.
func (r *Record) SetMCPServerURL(url string) {
	_ = r.write(func(r *Record) { r.MCPServerURL = url })
}

// SetContextHealth atomically updates the transcript-derived ContextHealth verdict.
func (r *Record) SetContextHealth(v domain.ContextHealthVerdict) {
	_ = r.write(func(r *Record) { r.ContextHealth = v })
}

// SetArtifacts atomically updates the in-memory Artifacts cache.
func (r *Record) SetArtifacts(blob *domain.SessionArtifactsBlob) {
	_ = r.write(func(r *Record) { r.Artifacts = blob })
}

// SetAutonomousTurn atomically updates the current turn counter and max-turns
// cap during an active autonomous run.
func (r *Record) SetAutonomousTurn(turn, maxTurns int32) {
	_ = r.write(func(r *Record) { r.AutonomousTurn, r.AutonomousMaxTurns = turn, maxTurns })
}

// SetAutonomousMode sets the autonomous mode flag and outcome string atomically.
// Pass outcome="" to clear it when enabling; the existing value is preserved
// unless explicitly overwritten by the caller.
func (r *Record) SetAutonomousMode(mode bool, outcome string) {
	_ = r.write(func(r *Record) {
		r.AutonomousMode = mode
		r.AutonomousOutcome = outcome
		if mode {
			r.AutonomousStopReason = "" // a new run starts with no stop reason
		}
	})
}

// SetAutonomousComplete clears the autonomous-mode flag and turn counters,
// and records the outcome ("done" or "stuck") atomically.
func (r *Record) SetAutonomousComplete(done bool) {
	_ = r.write(func(r *Record) {
		r.AutonomousMode, r.AutonomousTurn, r.AutonomousMaxTurns = false, 0, 0
		if done {
			r.AutonomousOutcome = "done"
		} else {
			r.AutonomousOutcome = "stuck"
		}
	})
}

// autonomousOutcomeForStop maps a StopReason to the wire outcome, which stays in
// {"", "done", "stuck"}: only an operator-requested stop shows no badge.
func autonomousOutcomeForStop(reason domain.StopReason) string {
	switch reason {
	case domain.StopReasonDone:
		return "done"
	case domain.StopReasonCancelledExternal:
		return ""
	default:
		return "stuck"
	}
}

func (r *Record) setAutonomousStopped(reason domain.StopReason, outcome string) error {
	return r.write(func(r *Record) {
		r.AutonomousMode, r.AutonomousTurn, r.AutonomousMaxTurns = false, 0, 0
		r.AutonomousOutcome = outcome
		r.AutonomousStopReason = reason
	})
}

// SetAutonomousStopped ends autonomy: clears mode and turn counters and records
// the wire outcome and the stop reason atomically. The error is non-nil only
// when the instance actor is gone, in which case nothing was written.
func (r *Record) SetAutonomousStopped(reason domain.StopReason) error {
	return r.setAutonomousStopped(reason, autonomousOutcomeForStop(reason))
}

// SetAutonomousStoppedQuiet is SetAutonomousStopped with the outcome forced to
// "", for stops no row or notification explains (boot-time clears), so the UI
// shows no "stuck" badge.
func (r *Record) SetAutonomousStoppedQuiet(reason domain.StopReason) error {
	return r.setAutonomousStopped(reason, "")
}

// SetAutonomousStopObserved records the stop reason and zeroes the turn
// counters but keeps AutonomousMode and the outcome, for a stop that is being
// recovered in place (approval gating keeps seeing autonomy as on).
func (r *Record) SetAutonomousStopObserved(reason domain.StopReason) error {
	return r.write(func(r *Record) {
		r.AutonomousTurn, r.AutonomousMaxTurns = 0, 0
		r.AutonomousStopReason = reason
	})
}

// ClearAutonomousStopReason drops the observed stop reason once a recovered
// stop's driver is re-attached, keeping mode and outcome.
func (r *Record) ClearAutonomousStopReason() error {
	return r.write(func(r *Record) { r.AutonomousStopReason = "" })
}

// StoreGitHubPRScalars writes the legacy PR URL and number alone, for a session that cannot hold
// a PR link; Instance.SetGitHubPR is the entry point.
func StoreGitHubPRScalars(r *Record, prURL string, prNumber int) {
	_ = r.write(func(r *Record) { r.GitHubPRURL, r.GitHubPRNumber = prURL, prNumber })
}

// StoreGitHubPRNumber writes the legacy PR number alone; Instance.SetGitHubPRNumber is the entry
// point.
func StoreGitHubPRNumber(r *Record, n int) {
	_ = r.write(func(r *Record) { r.GitHubPRNumber = n })
}

// SetLastPRStatusCheck records the time of the most recent PR-status fetch.
func (r *Record) SetLastPRStatusCheck(t time.Time) {
	_ = r.write(func(r *Record) { r.LastPRStatusCheck = t })
}

// SetArchivedAtLocked sets or clears ArchivedAt. It must run inside an actor command.
func SetArchivedAtLocked(r *Record, t *time.Time) {
	r.locked(func(r *Record) {
		r.ArchivedAt = t
		if t != nil {
			// Archiving auto-unpins; every archive path funnels through here.
			r.Pinned = false
		}
	})
}

// ArchiveAtIfNilLocked is the compare-and-set body of Instance's SetArchivedAtIfNil family. It
// reports whether it set the value, and publishes only then. It must run inside an actor command.
func ArchiveAtIfNilLocked(r *Record, t time.Time) bool {
	r.core.mu.Lock()
	defer r.core.mu.Unlock()
	if r.ArchivedAt != nil {
		return false
	}
	r.ArchivedAt = &t
	r.core.snapshot.Store(BuildSnapshot(r))
	return true
}

// StoreAltScreenActive publishes an alternate-screen observation; Instance calls it only when its
// tracker reports a real state change or a live tmux query answers.
func StoreAltScreenActive(r *Record, active bool) {
	_ = r.write(func(r *Record) { r.AltScreenActive, r.AltScreenBootstrapped = active, true })
}

// SetLastAddedToQueue records when this session was last added to the review queue. It is
// published because the snapshot embeds ReviewState, which persistence and the suppression check read.
func (r *Record) SetLastAddedToQueue(t time.Time) {
	_ = r.write(func(r *Record) { r.LastAddedToQueue = t })
}

// SetPinned sets the Pinned flag; pinning an archived session is rejected.
func (r *Record) SetPinned(v bool) error {
	return r.exec(func(r *Record) error {
		r.core.mu.Lock()
		defer r.core.mu.Unlock()
		if v && r.ArchivedAt != nil {
			return domain.ErrCannotPinArchivedSession
		}
		if r.Pinned != v {
			// Bump UpdatedAt: the web store drops upserts whose updatedAt is unchanged.
			TouchUpdatedAt(r)
		}
		r.Pinned = v
		r.core.snapshot.Store(BuildSnapshot(r))
		return nil
	})
}

// StoreInitialPromptSentAt publishes InitialPromptSentAt; Instance.SetInitialPromptSentAt also
// persists it.
func StoreInitialPromptSentAt(r *Record, t time.Time) {
	_ = r.write(func(r *Record) { r.InitialPromptSentAt = t })
}

// SetAutoYes sets the AutoYes flag. Used by daemon.go to opt in automated
// sessions to non-interactive behaviour.
func (r *Record) SetAutoYes(v bool) {
	_ = r.write(func(r *Record) { r.AutoYes = v })
}

// StoreAutoApprove publishes the AutoApprove flag; Instance.SetAutoApprove also persists it and
// restarts a running session.
func StoreAutoApprove(r *Record, v bool) error {
	return r.write(func(r *Record) { r.AutoApprove = v })
}

// SetCategory sets the session category.
func (r *Record) SetCategory(category string) {
	_ = r.write(func(r *Record) { r.Category = category })
}

// SetNote sets the session's free-form markdown note.
func (r *Record) SetNote(note string) {
	_ = r.write(func(r *Record) {
		r.Note = note
		// Bump UpdatedAt so the frontend's upsertSession no-op dedup (sessionsSlice.ts, keyed on
		// unchanged updatedAt) doesn't silently drop a note saved on an otherwise idle session.
		TouchUpdatedAt(r)
	})
}

// SetWorkingDir sets the working directory for this session.
func (r *Record) SetWorkingDir(dir string) {
	_ = r.write(func(r *Record) { r.WorkingDir = dir })
}

// SetPauseReason sets the reason this session was paused.
func (r *Record) SetPauseReason(reason string) {
	_ = r.write(func(r *Record) { r.PauseReason = reason })
}

// SetExitReason sets (or, passed "", clears) the reason this session's pane crashed.
func (r *Record) SetExitReason(reason string) {
	_ = r.write(func(r *Record) { r.ExitReason = reason })
}
