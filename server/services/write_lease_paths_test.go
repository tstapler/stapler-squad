package services

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/access"
	"github.com/tstapler/stapler-squad/server/services/sessionstream"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/writelease"
)

func leaseTestInstance(t *testing.T, title string) (*instance.Instance, *steerRecordingPM) {
	t.Helper()
	pm := &steerRecordingPM{}
	inst := instance.NewStartedInstanceForTest(t, title, pm)
	inst.SetLeaseFlag(&writelease.LeaseFlag{})
	return inst, pm
}

// T-WL-04 (steer half): the visible steer returns a retryable error with 0
// writes while the lease is held, and writes once it frees.
func TestSteerInstance_ShouldReturnRetryableBusyWithZeroWrites_WhenTheLeaseIsHeld(t *testing.T) {
	fix := setupForkTestFixture(t)
	inst, pm := leaseTestInstance(t, "steer-lease")
	held, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterDriver)
	require.True(t, ok)

	err := fix.svc.steerInternal(context.Background(), inst, "fix it")
	require.ErrorIs(t, err, writelease.ErrLeaseBusy)
	assert.Empty(t, pm.writes())

	held.Release()
	require.NoError(t, fix.svc.steerInternal(context.Background(), inst, "fix it"))
	assert.Equal(t, []string{"fix it", writelease.EnterKeySequence}, pm.writes())
	writelease.AssertLeaseFree(t, inst)
}

// A held lease is SteerBusy with no failure cooldown, so the same signature
// delivers as soon as the lease frees.
func TestSteerInstanceGuarded_ShouldReturnSteerBusyWithoutFailureCooldown_WhenTheLeaseIsHeld(t *testing.T) {
	fix := setupForkTestFixture(t)
	inst, pm := leaseTestInstance(t, "guarded-lease")
	fix.svc.guardedSteer.ready = func(*instance.Instance) notReadyReason { return notReadyNone }
	fix.svc.guardedSteer.verifyPane = func(context.Context, *instance.Instance) error { return nil }
	held, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterDriver)
	require.True(t, ok)

	out, err := fix.svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerBusy, out)
	assert.Empty(t, pm.writes())

	held.Release()
	out, err = fix.svc.SteerInstanceGuarded(context.Background(), inst, "sigA", "msg")
	require.NoError(t, err)
	assert.Equal(t, access.SteerDelivered, out, "no failure cooldown was recorded for the busy attempt")
}

func writeToSessionReq(id string) *connect.Request[sessionv1.WriteToSessionRequest] {
	return connect.NewRequest(&sessionv1.WriteToSessionRequest{SessionId: id, Input: "ls", PressEnter: true})
}

func newLeaseTerminalService(t *testing.T, insts ...*instance.Instance) *sessionstream.TerminalService {
	t.Helper()
	poller := session.NewReviewQueuePoller(queue.NewReviewQueue(), statusmgr.NewInstanceStatusManager(), nil)
	poller.SetInstances(insts)
	ts := sessionstream.NewTerminalService()
	ts.SetPoller(poller)
	return ts
}

// T-WL-04 (WriteToSession half) and T-WL-11's flag-off path.
func TestWriteToSession_ShouldReturnFailedPreconditionWithZeroWrites_WhenTheLeaseIsHeldAndWriteWhenTheFlagIsOff(t *testing.T) {
	inst, pm := leaseTestInstance(t, "wts-lease")
	ts := newLeaseTerminalService(t, inst)
	held, ok := inst.TryTerminalWriteLease(writelease.LeaseWriterDriver)
	require.True(t, ok)

	_, err := ts.WriteToSession(context.Background(), writeToSessionReq("wts-lease"))
	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.Empty(t, pm.writes())

	// Flag off: non-exclusive leases, so the write proceeds exactly as before.
	flag := &writelease.LeaseFlag{}
	flag.SetEnabled(false)
	inst.SetLeaseFlag(flag)
	_, err = ts.WriteToSession(context.Background(), writeToSessionReq("wts-lease"))
	require.NoError(t, err)
	assert.Equal(t, []string{"ls", writelease.EnterKeySequence}, pm.writes())

	held.Release()
	flag.SetEnabled(true)
	_, err = ts.WriteToSession(context.Background(), writeToSessionReq("wts-lease"))
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		l, free := inst.TryTerminalWriteLease(writelease.LeaseWriterOther)
		if free {
			l.Release()
		}
		return free
	}, 5*time.Second, time.Millisecond)
}
