package instance

// instance_approval.go contains review queue integration, approval state methods,
// and terminal timestamp coordination for Instance.

import (
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/sessionevents"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// GetReviewQueue returns the review queue for this instance.
func (i *Instance) GetReviewQueue() *queue.ReviewQueue {
	return i.reviewQueue
}

// SetReviewQueue sets the review queue for this instance.
func (i *Instance) SetReviewQueue(q *queue.ReviewQueue) {
	i.reviewQueue = q
}

// InstanceNotifier is the notification port Instance consumes. Its method set
// equals Notifier's (backlog_shared.go), so any Notifier satisfies it; it is
// declared here so Instance code does not depend on the backlog-owned type.
type InstanceNotifier interface {
	Notify(itemID, title, message string, notificationType int32, urgent, important bool)
	NotifySession(sessionID, title, message string, notificationType int32, urgent, important bool)
}

// GetNotifier returns the notifier for this instance, or nil if unset.
func (i *Instance) GetNotifier() InstanceNotifier {
	return i.notifier
}

// SetNotifier sets the notifier for this instance, used by
// markSessionPermanentlyFailed to push a proactive notification when the
// retry policy exhausts its attempt budget.
func (i *Instance) SetNotifier(notifier InstanceNotifier) {
	i.notifier = notifier
}

// NeedsReview returns true if this session is in the review queue.
func (i *Instance) NeedsReview() bool {
	if i.reviewQueue == nil {
		return false
	}
	return i.reviewQueue.Has(i.Title)
}

// GetReviewItem returns the review item for this instance if it exists.
func (i *Instance) GetReviewItem() (*queue.ReviewItem, bool) {
	if i.reviewQueue == nil {
		return nil, false
	}
	return i.reviewQueue.Get(i.Title)
}

// SetStatusManager sets the status manager for idle detection.
func (i *Instance) SetStatusManager(manager *statusmgr.InstanceStatusManager) {
	i.controllerManager.SetStatusManager(manager)
}

// GetStatusManager returns the status manager.
func (i *Instance) GetStatusManager() *statusmgr.InstanceStatusManager {
	return i.controllerManager.GetStatusManager()
}

// UpdateTerminalTimestamps is a coordinator method that bridges ProcessManager (I/O)
// with ReviewState (timestamp recording). It:
//  1. Calls processManager.FilterBanners/HasMeaningfulContent (I/O-ish, done before
//     touching the actor — same "no I/O inside the command" discipline as the other
//     *Locked helpers)
//  2. Routes the actual field mutation through the actor's send() — this is called
//     from the PTY-read hot path (server/services/session_service.go's StreamTerminal),
//     exactly the "callback that must not block the caller" case send() exists for
//     (see actor.go's doc comment). Routing through the actor instead of i.mu means
//     this mutation is serialized against every other actor command (transitionToLocked
//     et al.), which don't take i.mu either — caught by -race via a concurrent
//     StreamTerminal + StartController flow.
//  3. Delegates to ReviewState.UpdateTimestamps
//
// This method intentionally stays on Instance because it coordinates two sub-managers.
// The forceUpdate parameter bypasses meaningful content checking for user-initiated interactions.
func (i *Instance) UpdateTerminalTimestamps(content string, forceUpdate bool) {
	i.send(i.terminalTimestampUpdate(content, forceUpdate))
}

// UpdateTerminalTimestampsSync is UpdateTerminalTimestamps run through the actor and awaited, so
// the clock is already updated when it returns (the async form may still be queued).
func (i *Instance) UpdateTerminalTimestampsSync(content string) {
	update := i.terminalTimestampUpdate(content, false)
	_ = i.sendSyncErr(func(s *instanceState) error { update(s); return nil })
}

// terminalTimestampUpdate does the I/O-ish content classification outside the actor and returns
// the actor command that records the result.
func (i *Instance) terminalTimestampUpdate(content string, forceUpdate bool) func(*instanceState) {
	filteredContent := content
	shouldUpdateMeaningful := false

	if i.pm().HasSession() {
		if forceUpdate {
			shouldUpdateMeaningful = true
			filteredContent, _ = i.pm().FilterBanners(content)
		} else {
			hasMeaningful := i.pm().HasMeaningfulContent(content)
			log.ForSession(i.Title).Debug("HasMeaningfulContent check", "hasMeaningful", hasMeaningful, "bytes", len(content))
			if hasMeaningful {
				shouldUpdateMeaningful = true
				filteredContent, _ = i.pm().FilterBanners(content)
			}
		}
	}

	return func(s *instanceState) {
		// send() only auto-republishes the snapshot when a live actor is running
		// (runActor's loop, after every command); in the actor-less fallback path
		// (li == nil — e.g. plain-struct-literal tests) nothing else does this, so
		// the mutation above would never become visible via Snapshot(). Publish
		// explicitly here, matching transitionToLocked's own discipline — but only
		// when UpdateTimestamps actually changed something, so a terminal frame
		// with no meaningful content doesn't force a snapshot rebuild.
		//
		// UpdateTimestamps and the buildSnapshot read are done under i.mu so this
		// is ordered against legacy direct-lock setters (MarkViewed & co.) that
		// read these same fields via buildSnapshot under i.mu.Lock() from outside
		// the actor. See runActor's doc comment in actor.go.
		s.inst.mu().Lock()
		prevMeaningful := s.inst.LastMeaningfulOutput
		changed := updateReviewTimestamps(&s.inst.ReviewState, content, filteredContent, shouldUpdateMeaningful, s.inst.Title)
		if changed && !s.inst.LastMeaningfulOutput.Equal(prevMeaningful) {
			s.inst.touchLocked(sessionevents.SessionEventOutput, s.inst.LastMeaningfulOutput)
		}
		if changed {
			s.inst.snapshot().Store(BuildSnapshot(s.inst))
		}
		s.inst.mu().Unlock()
	}
}

// GetTimeSinceLastMeaningfulOutput returns how long ago meaningful output was recorded.
// Fast path: reads the atomic shadow (no lock) once initialised via SyncAtomicTimestamps
// or UpdateTimestamps. Fallback: Snapshot() when the atomic is zero (before first
// write, or in tests that set LastMeaningfulOutput directly) — not a fresh
// i.mu-guarded read, since i.mu doesn't synchronize with actor commands' direct
// field writes (see GetStatus's doc comment).
func (i *Instance) GetTimeSinceLastMeaningfulOutput() time.Duration {
	ns := i.LoadLastMeaningfulOutputNs()
	if ns != 0 {
		return time.Since(time.Unix(0, ns))
	}
	snap := i.Snapshot()
	return snap.TimeSinceLastMeaningfulOutput(snap.CreatedAt)
}

// GetTimeSinceLastTerminalUpdate delegates to ReviewState.TimeSinceLastTerminalUpdate.
// Falls back to time since creation if no terminal output has been recorded.
// Reads via Snapshot(), not i.mu.RLock() — see GetTimeSinceLastMeaningfulOutput.
func (i *Instance) GetTimeSinceLastTerminalUpdate() time.Duration {
	snap := i.Snapshot()
	return snap.TimeSinceLastTerminalUpdate(snap.CreatedAt)
}
