package session

import (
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
	return approvals
}

// applyHookApproval lets a pending hook approval decide the verdict: the agent is blocked on
// a person even when the terminal shows no prompt. A change of approval is a new episode, so
// the re-add limits cannot keep a queued item that lacks it or still names a finished one.
// It reports false when it removed a finished approval's item and nothing replaces it.
func (rqp *ReviewQueuePoller) applyHookApproval(snap *domain.InstanceSnapshot, result *DetectionResult) bool {
	approvals := rqp.pendingHookApprovals(snap)
	existing, queued := rqp.queue.Get(snap.Title)
	queuedID := ""
	if queued {
		queuedID = existing.Metadata[pendingApprovalIDKey]
	}
	if len(approvals) == 0 {
		if queuedID == "" {
			return true
		}
		result.NewEpisode = true
		if result.Action != DetectionActionSkip {
			return true
		}
		rqp.removeFromQueue(snap.Title)
		return false
	}
	a := highestRiskApproval(approvals)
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
