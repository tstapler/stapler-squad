package wsconn

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40))

	assert.Equal(t, mustHubSize(t, 120, 40), hub.NegotiatedSize())
	assert.Zero(t, hub.SubscriberCount(), "the prewarm subscriber must leave")
	assert.Positive(t, c.resizes.Load(), "the prewarm itself pays the pane resize")
}

func TestSizeHubAhead_should_MakeTheRealAttachSkipTheResize(t *testing.T) {
	t.Parallel()
	c := &resizeCountingController{}
	hub := newPrewarmHub(t, c)
	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40))
	paid := c.resizes.Load()

	real := hub.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	hub.RequestResize(context.Background(), real, mustHubSize(t, 120, 40))

	assert.Equal(t, paid, c.resizes.Load(), "a same-size attach after a prewarm must not resize the pane again")
}

func TestSizeHubAhead_should_NotSkipTheResize_When_TheRealAttachIsADifferentSize(t *testing.T) {
	t.Parallel()
	c := &resizeCountingController{}
	hub := newPrewarmHub(t, c)
	sizeHubAhead(context.Background(), hub, mustHubSize(t, 120, 40))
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

func TestPrewarmTerminal_should_NotStampLastViewedOrCreateAHub_When_BackendIsDead(t *testing.T) {
	t.Parallel()
	inst := firstPaintInstance(t, &paneFake{dead: true})
	before := inst.Snapshot().LastViewed
	req := &sessionv1.CurrentPaneRequest{Prewarm: true}
	cols, rows := int32(100), int32(30)
	req.TargetCols, req.TargetRows = &cols, &rows

	require.NoError(t, newFirstPaintHandler().prewarmTerminal(inst, req))

	_, hubExists := HubRegistry.hubs.Load("first-paint")
	assert.False(t, hubExists, "a dead session must not get a hub")
	assert.Equal(t, before, inst.Snapshot().LastViewed, "a prewarm never stamps last-viewed")
}

func TestPrewarmTerminal_should_IgnoreAHandshakeWithoutDimensions(t *testing.T) {
	t.Parallel()
	inst := firstPaintInstance(t, &paneFake{})
	require.NoError(t, newFirstPaintHandler().prewarmTerminal(inst, &sessionv1.CurrentPaneRequest{Prewarm: true}))
	_, hubExists := HubRegistry.hubs.Load("first-paint")
	assert.False(t, hubExists)
}

func TestHubNeedsNoWarm_should_SkipAViewedHubOrAnAlreadySizedOne(t *testing.T) {
	t.Parallel()
	size := mustHubSize(t, 120, 40)
	fresh := newPrewarmHub(t, &resizeCountingController{})
	assert.False(t, hubNeedsNoWarm(fresh, size), "a never-sized, unviewed hub is the warm target")

	sized := newPrewarmHub(t, &resizeCountingController{})
	sizeHubAhead(context.Background(), sized, size)
	assert.True(t, hubNeedsNoWarm(sized, size), "same size already negotiated")
	assert.False(t, hubNeedsNoWarm(sized, mustHubSize(t, 80, 24)))

	viewed := newPrewarmHub(t, &resizeCountingController{})
	viewed.AttachSubscriber(discardTransport{}, streamhub.SubscriberCapability{CanResize: true, ManualFirstPaint: true})
	assert.True(t, hubNeedsNoWarm(viewed, size), "a live viewer must not be shrunk")
}
