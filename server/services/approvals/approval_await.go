package approvals

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/server/services/approvalkit"
)

type waitEnd int

const (
	waitDecided waitEnd = iota
	waitExpired
	waitCanceled
)

// awaitDecision blocks until a decision, expiry or disconnect. A decision already queued
// wins: its RPC has reported success. Removing the record first stops any later one.
func awaitDecision(ctx context.Context, store *approvalkit.ApprovalStore, approval *approvalkit.PendingApproval, expired <-chan time.Time) (approvalkit.ApprovalDecision, waitEnd) {
	var ended waitEnd
	select {
	case d := <-approval.Decisions():
		return d, waitDecided
	case <-expired:
		ended = waitExpired
	case <-ctx.Done():
		ended = waitCanceled
	}
	store.Remove(approval.ID)
	select {
	case d := <-approval.Decisions():
		return d, waitDecided
	default:
		return approvalkit.ApprovalDecision{}, ended
	}
}
