package session

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
)

// hookApprovalFixture is a session with no controller and no terminal prompt, silent long
// enough to be stale: the only sign it is blocked is the approval the hook stored by UUID.
func hookApprovalFixture(t *testing.T) (*ReviewQueuePoller, *instance.Instance, *stubApprovalMetadataProvider) {
	t.Helper()
	poller, _ := newSimpleTestPollerWithManager()
	inst := instance.NewWithData(fields.Data{
		Title:       "hook-only",
		UUID:        "uuid-hook-only",
		Status:      domain.Active,
		CreatedAt:   time.Now().Add(-time.Hour),
		ReviewState: domain.ReviewState{LastMeaningfulOutput: time.Now().Add(-time.Hour)},
	})
	inst.MarkStarted()
	provider := &stubApprovalMetadataProvider{bySessionID: map[string][]domain.ApprovalMetadata{}}
	poller.SetApprovalProvider(provider)
	poller.AddInstance(inst)
	return poller, inst, provider
}

func pendingBash(id string) []domain.ApprovalMetadata {
	return []domain.ApprovalMetadata{{ApprovalID: id, ToolName: "Bash", CreatedAt: time.Now()}}
}

func TestReviewQueuePoller_should_QueueApprovalPending_When_OnlyTheHookReportsIt(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	provider.bySessionID[inst.UUID] = pendingBash("approval-1")

	poller.checkSession(inst, nil)

	item, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, queue.ReasonApprovalPending, item.Reason)
	assert.Equal(t, "approval-1", item.Metadata["pending_approval_id"])
}

// An item queued moments earlier (stale here, or a terminal-detected prompt) must pick the
// approval up at once instead of waiting out the re-add limit.
func TestReviewQueuePoller_should_AttachApproval_When_ItemWasJustQueued(t *testing.T) {
	t.Parallel()
	poller, inst, provider := hookApprovalFixture(t)
	poller.checkSession(inst, nil)
	before, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	require.Equal(t, queue.ReasonStale, before.Reason)

	provider.bySessionID[inst.UUID] = pendingBash("approval-1")
	poller.checkSession(inst, nil)

	item, ok := poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, queue.ReasonApprovalPending, item.Reason)
	assert.Equal(t, "approval-1", item.Metadata["pending_approval_id"])

	provider.bySessionID[inst.UUID] = pendingBash("approval-2")
	poller.checkSession(inst, nil)
	item, ok = poller.queue.Get(inst.Title)
	require.True(t, ok)
	assert.Equal(t, "approval-2", item.Metadata["pending_approval_id"])

	delete(provider.bySessionID, inst.UUID)
	poller.checkSession(inst, nil)
	if item, ok = poller.queue.Get(inst.Title); ok {
		assert.Empty(t, item.Metadata["pending_approval_id"], "a finished approval must not keep its buttons")
	}
}
