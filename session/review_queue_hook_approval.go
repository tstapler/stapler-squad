package session

import (
	"slices"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/queue"
)

const pendingApprovalIDKey = "pending_approval_id"

// pendingHookApprovals looks approvals up by UUID, then Title: they are stored under the
// session's stable ID (UUID when it has one), while queue items are keyed by Title.
func (rqp *ReviewQueuePoller) pendingHookApprovals(snap *domain.InstanceSnapshot) []domain.ApprovalMetadata {
	rqp.mu.RLock()
	provider := rqp.approvalProvider
	rqp.mu.RUnlock()
	if provider == nil {
		return nil
	}
	approvals := provider.GetApprovalMetadataBySession(snap.UUID)
	if len(approvals) == 0 && snap.UUID != snap.Title {
		approvals = provider.GetApprovalMetadataBySession(snap.Title)
	}
	return slices.DeleteFunc(approvals, func(a domain.ApprovalMetadata) bool {
		_, dismissed := rqp.dismissedOrphans.Load(a.ApprovalID)
		return a.Orphaned && dismissed
	})
}

// decidingApproval picks the approval that may override the terminal verdict. A live one
// always may. An orphan (restored after a restart, possibly long answered) yields to an
// acknowledgment and to a Remove verdict, which also dismisses it for good.
func (rqp *ReviewQueuePoller) decidingApproval(snap *domain.InstanceSnapshot, action DetectionAction) (domain.ApprovalMetadata, bool) {
	approvals := rqp.pendingHookApprovals(snap)
	if len(approvals) == 0 {
		return domain.ApprovalMetadata{}, false
	}
	best := highestRiskApproval(approvals)
	if !best.Orphaned {
		return best, true
	}
	if action == DetectionActionRemove {
		for _, a := range approvals {
			rqp.dismissedOrphans.Store(a.ApprovalID, struct{}{})
		}
		return domain.ApprovalMetadata{}, false
	}
	approvals = slices.DeleteFunc(approvals, func(a domain.ApprovalMetadata) bool {
		return snap.LastAcknowledged.After(a.CreatedAt)
	})
	if len(approvals) == 0 {
		return domain.ApprovalMetadata{}, false
	}
	return highestRiskApproval(approvals), true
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
	if queued {
		result.NewEpisode = queuedID != a.ApprovalID
	} else {
		result.NewEpisode = a.CreatedAt.After(snap.LastAcknowledged)
	}
	return true
}
