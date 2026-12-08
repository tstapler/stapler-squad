package session

import (
	"maps"
	"slices"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/queue"
)

const pendingApprovalIDKey = "pending_approval_id"

// approvalMetadataKeys is every item metadata key enrichApprovalMetadata owns.
var approvalMetadataKeys = []string{
	pendingApprovalIDKey, "tool_name", "tool_input_command", "tool_input_file", "cwd",
	"orphaned", "escalation_reason", "escalation_reason_category", "risk_level",
}

// WithCurrentApproval returns a copy of a queued item describing the approval its buttons
// should resolve now, or none. Without an approval provider the item is returned as is.
func (rqp *ReviewQueuePoller) WithCurrentApproval(item *queue.ReviewItem) *queue.ReviewItem {
	rqp.mu.RLock()
	wired := rqp.approvalProvider != nil
	rqp.mu.RUnlock()
	if !wired || item.Reason != queue.ReasonApprovalPending {
		return item
	}
	snap := &domain.InstanceSnapshot{Title: item.SessionID, UUID: item.SessionID}
	if inst := rqp.FindInstance(item.SessionID); inst != nil {
		snap = inst.Snapshot()
	}
	current := *item
	current.Metadata = maps.Clone(item.Metadata)
	rqp.enrichApprovalMetadata(&current, snap)
	return &current
}

// pendingHookApprovals returns the approvals a person can still act on: all live ones, and
// orphans (restored after a restart, possibly long answered) neither dismissed nor
// acknowledged. The verdict and the item metadata both go through this filter.
func (rqp *ReviewQueuePoller) pendingHookApprovals(snap *domain.InstanceSnapshot) []domain.ApprovalMetadata {
	rqp.mu.RLock()
	provider := rqp.approvalProvider
	rqp.mu.RUnlock()
	if provider == nil {
		return nil
	}
	// Approvals are stored under the session's UUID (Title only as a fallback), while queue
	// items are keyed by Title.
	approvals := provider.GetApprovalMetadataBySession(snap.UUID)
	if len(approvals) == 0 && snap.UUID != snap.Title {
		approvals = provider.GetApprovalMetadataBySession(snap.Title)
	}
	return slices.DeleteFunc(slices.Clone(approvals), func(a domain.ApprovalMetadata) bool {
		_, dismissed := rqp.dismissedOrphans.Load(a.ApprovalID)
		return a.Orphaned && (dismissed || a.AcknowledgedOrphan(snap.LastAcknowledged))
	})
}

// decidingApproval picks the approval that may override the terminal verdict. An orphan
// yields to a Remove verdict, which also dismisses it for good.
func (rqp *ReviewQueuePoller) decidingApproval(snap *domain.InstanceSnapshot, action DetectionAction) (domain.ApprovalMetadata, bool) {
	approvals := rqp.pendingHookApprovals(snap)
	if len(approvals) == 0 {
		return domain.ApprovalMetadata{}, false
	}
	best := highestRiskApproval(approvals)
	if best.Orphaned && action == DetectionActionRemove {
		// The best is an orphan only when all of them are.
		for _, a := range approvals {
			rqp.dismissedOrphans.Store(a.ApprovalID, struct{}{})
		}
		return domain.ApprovalMetadata{}, false
	}
	return best, true
}

// applyHookApproval lets a pending hook approval decide the verdict: the agent is blocked on
// a person even when the terminal shows no prompt. A change of approval is a new episode, so
// the re-add limits cannot keep a queued item that lacks it or still names a finished one.
// It reports false when it removed a finished approval's item and nothing replaces it.
func (rqp *ReviewQueuePoller) applyHookApproval(snap *domain.InstanceSnapshot, result *DetectionResult) bool {
	a, blocked := rqp.decidingApproval(snap, result.Action)
	existing, queued := rqp.queue.Get(snap.Title)
	queuedID := ""
	if queued {
		queuedID = existing.Metadata[pendingApprovalIDKey]
	}
	// A prompt the terminal shows right now outranks an orphan.
	if blocked && a.Orphaned && result.Action == DetectionActionAdd && isNeedsHumanReason(result.Reason) && result.Reason != queue.ReasonApprovalPending {
		blocked = false
	}
	if !blocked {
		if queuedID == "" {
			return true
		}
		result.NewEpisode = true
		if result.Action == DetectionActionAdd {
			return true
		}
		// Remove directly: handleDetectedRemove would keep a controller-less prompt item.
		rqp.removeFromQueue(snap.Title)
		return false
	}
	if result.Action != DetectionActionAdd || result.Reason != queue.ReasonApprovalPending {
		result.Context = "Permission required: " + a.ToolName
	}
	result.Action, result.Reason, result.Priority = DetectionActionAdd, queue.ReasonApprovalPending, queue.PriorityHigh
	result.ClaudeStatus = detection.StatusNeedsApproval
	// An unqueued approval always passes grace: acknowledgments are per session, so the one
	// sent after resolving another approval says nothing about this one, which would
	// otherwise stay hidden until its hook expired.
	result.NewEpisode = !queued || queuedID != a.ApprovalID
	return true
}
