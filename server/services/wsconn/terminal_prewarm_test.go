package wsconn

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/featureflags"
	"github.com/tstapler/stapler-squad/server/services/streamhubrollout"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/procbackend"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/streamhub"
)

// resizeCountingController counts the pane resizes the hub applies.
type resizeCountingController struct {
	fakeSessionController
	resizes atomic.Int32
}

func (c *resizeCountingController) SetWindowSizeContext(context.Context, int, int) error {
	c.resizes.Add(1)
	return nil
}

func newPrewarmHub(t *testing.T, c streamhub.SessionController) *streamhub.StreamHub {
	t.Helper()
	hub := streamhub.NewStreamHub("prewarm", c, streamhub.WithTeardownGrace(time.Hour),
		streamhub.WithQuiescenceTimeout(5*time.Millisecond), streamhub.WithQuiescenceQuietPeriod(time.Millisecond))
	t.Cleanup(func() { _ = hub.ForceTeardown() })
	return hub
}

func TestSizeHubAhead_should_LeaveSizeNegotiatedAndNoSubscriber(t *testing.T) {
	t.Parallel()
	c := &resizeCountingController{}
	hub := newPrewarmHub(t, c)

	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40), testWriter())

	assert.Equal(t, mustHubSize(t, 120, 40), hub.NegotiatedSize())
	assert.Zero(t, hub.SubscriberCount(), "the prewarm subscriber must leave")
	assert.Positive(t, c.resizes.Load(), "the prewarm itself pays the pane resize")
}

func TestSizeHubAhead_should_MakeTheRealAttachSkipTheResize(t *testing.T) {
	t.Parallel()
	c := &resizeCountingController{}
	hub := newPrewarmHub(t, c)
	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40), testWriter())
	paid := c.resizes.Load()

	real := hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	hub.RequestResize(context.Background(), real, mustHubSize(t, 120, 40))

	assert.Equal(t, paid, c.resizes.Load(), "a same-size attach after a prewarm must not resize the pane again")
}

func TestSizeHubAhead_should_NotSkipTheResize_When_TheRealAttachIsADifferentSize(t *testing.T) {
	t.Parallel()
	c := &resizeCountingController{}
	hub := newPrewarmHub(t, c)
	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40), testWriter())
	paid := c.resizes.Load()

	real := hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	hub.RequestResize(context.Background(), real, mustHubSize(t, 90, 30))

	assert.Greater(t, c.resizes.Load(), paid)
}

func TestAlreadyLive_should_BeFalse_When_TheBackendIsDead_And_TrueWhenAlive(t *testing.T) {
	t.Parallel()
	assert.False(t, alreadyLive(firstPaintInstance(t, &paneFake{dead: true})))
	assert.True(t, alreadyLive(firstPaintInstance(t, &paneFake{})))
}

// prewarmPane is a live pane whose control mode and resizes are inert, so a prewarm runs end to end.
type prewarmPane struct{ paneFake }

func (*prewarmPane) GetSessionIdentifier() string                         { return "" }
func (*prewarmPane) StartControlMode() error                              { return nil }
func (*prewarmPane) StopControlMode() error                               { return nil }
func (*prewarmPane) SetWindowSizeContext(context.Context, int, int) error { return nil }
func (*prewarmPane) SetWindowSize(int, int) error                         { return nil }
func (*prewarmPane) SubscribeToControlModeUpdates() (string, chan []byte) {
	ch := make(chan []byte)
	return "prewarm", ch
}
func (*prewarmPane) UnsubscribeFromControlModeUpdates(string) {}

// prewarmFixture is a live hub-path session with the prefetch flag on.
func prewarmFixture(t *testing.T, title string) (*ConnectRPCWebSocketHandler, *instance.Instance, *sessionv1.CurrentPaneRequest, string) {
	t.Helper()
	bkfFlagWriter(t)(featureflags.ReviewQueuePrefetchFlagName, true)
	inst := instance.NewManagedStartedInstanceForTest(t, title, procbackend.NewTymuxBackend(&prewarmPane{}))
	h := newFirstPaintHandler()
	h.flags = defaultFlags()
	cols, rows := int32(120), int32(40)
	req := &sessionv1.CurrentPaneRequest{Prewarm: true, TargetCols: &cols, TargetRows: &rows}
	snap := inst.Snapshot()
	return h, inst, req, streamhubrollout.StreamHubSessionKey(snap.TmuxNameTitle(), snap.TmuxPrefix)
}

func TestPrewarmTerminal_should_RefuseAndCreateNoHub_When_TheFlagIsOff(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-flag-off")
	bkfFlagWriter(t)(featureflags.ReviewQueuePrefetchFlagName, false)

	require.ErrorIs(t, h.prewarmTerminal(context.Background(), inst, req), errPrewarmSkipped)

	_, hubExists := HubRegistry.hubs.Load(key)
	assert.False(t, hubExists)
}

func TestPrewarmTerminal_should_Skip_When_TheBackendIsDeadOrNoSizeGiven_And_StampNothing(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-skips")
	before := inst.Snapshot().LastViewed
	require.ErrorIs(t, h.prewarmTerminal(context.Background(), inst, &sessionv1.CurrentPaneRequest{Prewarm: true}), errPrewarmSkipped, "no dimensions")

	dead := instance.NewManagedStartedInstanceForTest(t, "prewarm-dead", procbackend.NewTymuxBackend(&prewarmPane{paneFake: paneFake{dead: true}}))
	require.ErrorIs(t, h.prewarmTerminal(context.Background(), dead, req), errPrewarmSkipped, "dead backend")

	_, hubExists := HubRegistry.hubs.Load(key)
	assert.False(t, hubExists)
	deadSnap := dead.Snapshot()
	_, deadHub := HubRegistry.hubs.Load(streamhubrollout.StreamHubSessionKey(deadSnap.TmuxNameTitle(), deadSnap.TmuxPrefix))
	assert.False(t, deadHub, "a dead session must not get a hub")
	assert.Equal(t, before, inst.Snapshot().LastViewed)
}

func TestPrewarmTerminal_should_Skip_When_TheHubHasAViewer(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-viewed")
	snap := inst.Snapshot()
	hub, err := HubRegistry.GetOrCreate(key, streamhub.TapName(snap.Title), newInstanceHubController(inst))
	require.NoError(t, err)
	hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{})

	require.ErrorIs(t, h.prewarmTerminal(context.Background(), inst, req), errPrewarmSkipped)
	assert.Zero(t, hub.NegotiatedSize(), "a viewer's pane must not be resized")
}

func TestPrewarmTerminal_should_Skip_When_AllSlotsAreTaken(t *testing.T) {
	h, inst, req, _ := prewarmFixture(t, "prewarm-slots")
	for i := 0; i < cap(prewarmSlots); i++ {
		prewarmSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for i := 0; i < cap(prewarmSlots); i++ {
			<-prewarmSlots
		}
	})

	require.ErrorIs(t, h.prewarmTerminal(context.Background(), inst, req), errPrewarmSkipped)
}

func TestPrewarmTerminal_should_SizeTheHubWithoutStamping_And_SkipWhenAlreadySized(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-happy")
	before := inst.Snapshot().LastViewed

	require.NoError(t, h.prewarmTerminal(context.Background(), inst, req))

	hub, ok := HubRegistry.hubs.Load(key)
	require.True(t, ok)
	got := hub
	assert.Equal(t, mustHubSize(t, 120, 40), got.NegotiatedSize())
	assert.Zero(t, got.SubscriberCount())
	assert.Equal(t, before, inst.Snapshot().LastViewed)
	require.NoError(t, h.prewarmTerminal(context.Background(), inst, req), "an already-sized hub is warm")
}

func TestPrewarmTerminal_should_NotRecordTheSize_When_ItsContextIsCancelled(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-cancelled")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ErrorIs(t, h.prewarmTerminal(ctx, inst, req), errPrewarmSkipped)

	if hub, ok := HubRegistry.hubs.Load(key); ok { // an already-ended context may stop before the hub exists
		assert.Zero(t, hub.NegotiatedSize(), "a cut-short resize must be redone by the next attach")
	}
}

func TestPrewarmTerminal_should_Skip_When_ASessionPrewarmIsAlreadyRunning(t *testing.T) {
	h, inst, req, key := prewarmFixture(t, "prewarm-dup")
	require.True(t, registerPrewarm(key, func() {}))
	t.Cleanup(func() { unregisterPrewarm(key) })

	require.ErrorIs(t, h.prewarmTerminal(context.Background(), inst, req), errPrewarmSkipped)
}

func TestCancelPrewarm_should_CancelTheRunningPrewarm_And_BeNoOpWithout(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Cleanup(func() { recentAttaches.Delete("no-such-session"); recentAttaches.Delete("cancel-me") })
	cancelPrewarm("no-such-session")
	recentAttaches.Delete("no-such-session")
	require.True(t, registerPrewarm("cancel-me", cancel))
	defer unregisterPrewarm("cancel-me")

	cancelPrewarm("cancel-me")

	assert.Error(t, ctx.Err())
}

func TestWatchClientGone_should_CancelOnDisconnect_And_StopWithoutHanging(t *testing.T) {
	t.Parallel()
	stream, conn, cleanup := createTestWebSocketPair(t)
	defer cleanup()
	ctx, stop := watchClientGone(stream)
	require.NoError(t, ctx.Err())
	require.NoError(t, conn.Close())
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("client disconnect did not cancel the prewarm context")
	}
	stop()

	stream2, _, cleanup2 := createTestWebSocketPair(t)
	defer cleanup2()
	ctx2, stop2 := watchClientGone(stream2)
	began := time.Now()
	stop2()
	assert.Error(t, ctx2.Err(), "stop releases the watcher")
	assert.Less(t, time.Since(began), 500*time.Millisecond, "the read deadline must unblock the reader, not the 1 s cap")
}

func TestRegisterPrewarm_should_BackOff_When_ARealAttachJustStarted(t *testing.T) {
	t.Parallel()
	const name = "backoff-session"
	t.Cleanup(func() { recentAttaches.Delete(name); unregisterPrewarm(name) })

	cancelPrewarm(name)
	assert.False(t, registerPrewarm(name, func() {}), "a prewarm racing a fresh attach must not start")

	recentAttaches.Store(name, time.Now().Add(-2*attachBackoff))
	assert.True(t, registerPrewarm(name, func() {}), "the back-off expires")
}

func TestRegisterPrewarm_should_Refuse_When_ARealAttachStampsBetweenTheCheckAndTheClaim(t *testing.T) {
	const name = "claim-race-session"
	t.Cleanup(func() { afterPrewarmClaim = nil; recentAttaches.Delete(name); unregisterPrewarm(name) })
	afterPrewarmClaim = cancelPrewarm // the attach lands in the window, finding nothing registered to cancel yet

	assert.False(t, registerPrewarm(name, func() {}), "a prewarm that lost the race must not run")
	_, inflight := inflightPrewarms.Load(name)
	assert.False(t, inflight, "and must not leave its claim behind")
}

func TestSizeHubAhead_should_ReportFalse_When_ReadOnlyOrViewed(t *testing.T) {
	t.Parallel()
	hub := newPrewarmHub(t, &resizeCountingController{})
	assert.False(t, sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40), nil), "read-only")
	hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{})
	assert.False(t, sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40), testWriter()), "viewed")
	assert.Zero(t, hub.NegotiatedSize())
}
