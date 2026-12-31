package approvals

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/approvalkit"
)

func flagOn() bool { return true }

func resolveViaRPC(svc *ApprovalService, id, decision string) (*connect.Response[sessionv1.ResolveApprovalResponse], error) {
	return svc.ResolveApproval(context.Background(), connect.NewRequest(
		&sessionv1.ResolveApprovalRequest{ApprovalId: id, Decision: decision}))
}

func TestResolveApproval_should_Fail_When_TheApprovalSurvivedAServerRestart(t *testing.T) {
	t.Parallel()
	for _, decision := range []string{"allow", "deny"} {
		t.Run(decision, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "pending_approvals.json")
			before := approvalkit.NewApprovalStore(path)
			require.NoError(t, before.Create(newTestPendingApproval("a1", "s1", "Bash")))

			reloaded := approvalkit.NewApprovalStore(path)
			reloaded.SetDeliveryCheck(flagOn)
			_, err := resolveViaRPC(NewApprovalService(reloaded), "a1", decision)

			assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
			assert.ErrorIs(t, err, approvalkit.ErrApprovalOrphaned)
			assertApprovalGone(t, err)
			_, stillListed := reloaded.Get("a1")
			assert.False(t, stillListed, "an orphaned record is cleared by the refused attempt")
		})
	}
}

func TestResolveApproval_should_Fail_When_TheHookHasStoppedWaiting(t *testing.T) {
	t.Parallel()
	store := approvalkit.NewApprovalStore("")
	store.SetDeliveryCheck(flagOn)
	a := newTestPendingApproval("a1", "s1", "Bash")
	a.ExpiresAt = time.Now().Add(-time.Second)
	require.NoError(t, store.Create(a))

	_, err := resolveViaRPC(NewApprovalService(store), "a1", "allow")

	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.ErrorIs(t, err, approvalkit.ErrApprovalExpired)
	assertApprovalGone(t, err)
	select {
	case d := <-a.Decisions():
		t.Fatalf("decision %q was queued for a hook that had stopped waiting", d.Behavior)
	default:
	}
}

func TestResolveApproval_should_KeepTheOldAnswer_When_TheDeliveryCheckIsOff(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pending_approvals.json")
	before := approvalkit.NewApprovalStore(path)
	require.NoError(t, before.Create(newTestPendingApproval("a1", "s1", "Bash")))
	reloaded := approvalkit.NewApprovalStore(path)
	expired := newTestPendingApproval("a2", "s1", "Bash")
	expired.ExpiresAt = time.Now().Add(-time.Second)
	require.NoError(t, reloaded.Create(expired))

	for _, id := range []string{"a1", "a2"} {
		_, err := resolveViaRPC(NewApprovalService(reloaded), id, "allow")
		assert.NoError(t, err, id)
	}
}

func TestResolveApproval_should_TellEveryClient_When_TheDecisionCannotBeDelivered(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "pending_approvals.json")
	require.NoError(t, approvalkit.NewApprovalStore(path).Create(newTestPendingApproval("orphaned", "s1", "Bash")))
	store := approvalkit.NewApprovalStore(path)
	store.SetDeliveryCheck(flagOn)
	expired := newTestPendingApproval("expired", "s2", "Bash")
	expired.ExpiresAt = time.Now().Add(-time.Second)
	require.NoError(t, store.Create(expired))

	for id, want := range map[string]struct{ session, stamp string }{
		"orphaned": {"s1", "canceled"}, "expired": {"s2", "timeout"},
	} {
		spy, bus := &spyNotificationStore{}, events.NewEventBus(10)
		svc := NewApprovalService(store)
		svc.SetNotificationStore(spy)
		svc.SetEventBus(bus)
		ch, _ := bus.Subscribe(t.Context())

		_, err := resolveViaRPC(svc, id, "allow")

		require.Error(t, err, id)
		assert.Equal(t, []string{"set:" + id, "read:" + id}, spy.callLog, id)
		assert.Equal(t, want.stamp, spy.records[id].Metadata["approval_decision"], id)
		select {
		case event := <-ch:
			assert.Equal(t, pkgevents.EventApprovalResponse, event.Type, id)
			assert.Equal(t, want.session, event.SessionID, id)
			assert.False(t, event.Approved, id)
		case <-time.After(time.Second):
			t.Fatalf("%s: no response event", id)
		}
	}
}

func assertApprovalGone(t *testing.T, err error) {
	t.Helper()
	var connErr *connect.Error
	require.ErrorAs(t, err, &connErr)
	assert.Equal(t, "true", connErr.Meta().Get("approval-gone"))
}
