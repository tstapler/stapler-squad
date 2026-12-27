package reviewqueuerpc

import (
	"context"
	"maps"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/approvalkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// setupRQSFixture creates a ReviewQueueService wired with real SQLite storage and a
// ReviewQueuePoller. It mirrors the setupForkTestFixture pattern.
func setupRQSFixture(t *testing.T) (rqs *ReviewQueueService, poller *session.ReviewQueuePoller, storage *session.Storage, cleanup func()) {
	t.Helper()

	repo := session.NewTestEntRepository(t)

	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)

	bus := events.NewEventBus(16)
	queue := queue.NewReviewQueue()
	statusMgr := statusmgr.NewInstanceStatusManager()
	poller = session.NewReviewQueuePoller(queue, statusMgr, nil)

	rqs = NewReviewQueueService(queue, storage, bus)
	rqs.SetReviewQueuePoller(poller)

	cleanup = func() {
		bus.Close()
	}
	return
}

// TestAcknowledgeSession_UpdatesLiveInstance verifies that AcknowledgeSession modifies
// the live in-memory instance held by the poller rather than replacing it with a fresh
// copy from LoadInstances. Replacing poller instances discards live state (PTY handles,
// controllers, etc.) on every instance, not just the one being acknowledged.
func TestAcknowledgeSession_UpdatesLiveInstance(t *testing.T) {
	t.Parallel()
	rqs, poller, storage, cleanup := setupRQSFixture(t)
	t.Cleanup(cleanup)

	// Persist a paused instance so AcknowledgeSession can find it in storage.
	persisted := instance.NewWithData(fields.Data{
		Title:   "sess-1",
		Path:    "/tmp/test",
		Status:  domain.Paused,
		Program: "claude",
	})
	require.NoError(t, storage.AddInstance(persisted))

	// Register the sentinel with the poller — this represents the live in-memory state.
	sentinel := persisted
	poller.SetInstances([]*instance.Instance{sentinel})

	_, err := rqs.AcknowledgeSession(context.Background(), connect.NewRequest(&sessionv1.AcknowledgeSessionRequest{
		Id: "sess-1",
	}))
	require.NoError(t, err)

	// The poller must still hold the exact same pointer — not a fresh copy from
	// LoadInstances. Replacing it discards live PTY/controller state on ALL instances.
	found := poller.FindInstance("sess-1")
	require.NotNil(t, found, "instance should still be in poller after acknowledge")
	if found != sentinel {
		t.Error("AcknowledgeSession replaced the live poller instance with a fresh copy; " +
			"the sentinel pointer must remain unchanged so live state is preserved",
		)
	}

	// The live sentinel itself must have been acknowledged.
	if sentinel.LastAcknowledged.IsZero() {
		t.Error("AcknowledgeSession did not call MarkAcknowledged on the live sentinel instance")
	}
}

// TestAcknowledgeSession_UnknownSession verifies that AcknowledgeSession succeeds
// gracefully when the session ID is not in storage (external session / corrupt ID).
func TestAcknowledgeSession_UnknownSession(t *testing.T) {
	t.Parallel()
	rqs, _, _, cleanup := setupRQSFixture(t)
	t.Cleanup(cleanup)

	resp, err := rqs.AcknowledgeSession(context.Background(), connect.NewRequest(&sessionv1.AcknowledgeSessionRequest{
		Id: "nonexistent-session",
	}))
	require.NoError(t, err)
	require.True(t, resp.Msg.Success)
}

// Queue items are keyed by Title but hook approvals by session UUID.
func TestGetReviewQueue_should_AttachApprovalID_When_ApprovalIsStoredByUUID(t *testing.T) {
	t.Parallel()
	rqs, poller, _, cleanup := setupRQSFixture(t)
	t.Cleanup(cleanup)

	inst := instance.NewWithData(fields.Data{Title: "by-title", UUID: "by-uuid", Status: domain.Active})
	poller.SetInstances([]*instance.Instance{inst})
	store := approvalkit.NewApprovalStore("")
	require.NoError(t, store.Create(&approvalkit.PendingApproval{ID: "approval-1", SessionID: "by-uuid", ToolName: "Bash"}))
	poller.SetApprovalProvider(store)
	rqs.GetQueue().Add(&queue.ReviewItem{SessionID: "by-title", SessionName: "by-title", Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh})

	resp, err := rqs.GetReviewQueue(context.Background(), connect.NewRequest(&sessionv1.GetReviewQueueRequest{}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.ReviewQueue.Items, 1)
	require.Equal(t, "approval-1", resp.Msg.ReviewQueue.Items[0].Metadata["pending_approval_id"])
}

// A response must never pair one approval's ID with another's command, directory or risk:
// the user would read the first and approve the second.
func TestGetReviewQueue_should_ReplaceAllApprovalMetadata_When_ItemNamesAnotherApproval(t *testing.T) {
	t.Parallel()
	stale := map[string]string{
		"pending_approval_id": "finished", "tool_name": "Bash", "tool_input_command": "ls",
		"cwd": "/safe", "risk_level": "low", "orphaned": "true", "unrelated": "kept",
	}
	for name, tc := range map[string]struct {
		pending []*approvalkit.PendingApproval
		want    map[string]string
	}{
		"replaced": {
			pending: []*approvalkit.PendingApproval{
				{ID: "orphan", SessionID: "s", Orphaned: true, RiskLevel: "critical"},
				{ID: "live", SessionID: "s", ToolName: "Write", ToolInput: map[string]interface{}{"file_path": "/etc/hosts"}},
			},
			want: map[string]string{"pending_approval_id": "live", "tool_name": "Write", "tool_input_file": "/etc/hosts", "unrelated": "kept"},
		},
		"none left": {want: map[string]string{"unrelated": "kept"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rqs, poller, _, cleanup := setupRQSFixture(t)
			t.Cleanup(cleanup)
			store := approvalkit.NewApprovalStore("")
			for _, a := range tc.pending {
				require.NoError(t, store.Create(a))
			}
			poller.SetApprovalProvider(store)
			queued := &queue.ReviewItem{SessionID: "s", Reason: queue.ReasonApprovalPending, Priority: queue.PriorityHigh, Metadata: maps.Clone(stale)}
			rqs.GetQueue().Add(queued)

			resp, err := rqs.GetReviewQueue(context.Background(), connect.NewRequest(&sessionv1.GetReviewQueueRequest{}))

			require.NoError(t, err)
			require.Len(t, resp.Msg.ReviewQueue.Items, 1)
			require.Equal(t, tc.want, resp.Msg.ReviewQueue.Items[0].Metadata)
			require.Equal(t, stale, queued.Metadata, "the queued item must not be mutated by a read")
		})
	}
}

// TestAcknowledgeSession_EmptyID verifies that a missing session ID returns InvalidArgument.
func TestAcknowledgeSession_EmptyID(t *testing.T) {
	t.Parallel()
	rqs, _, _, cleanup := setupRQSFixture(t)
	t.Cleanup(cleanup)

	_, err := rqs.AcknowledgeSession(context.Background(), connect.NewRequest(&sessionv1.AcknowledgeSessionRequest{
		Id: "",
	}))
	require.Error(t, err)
	var connectErr *connect.Error
	require.ErrorAs(t, err, &connectErr)
	require.Equal(t, connect.CodeInvalidArgument, connectErr.Code())
}
