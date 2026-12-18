package streamhub_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/streamhub"
)

// gatedFirstResizeController parks its first pane resize until release is closed.
type gatedFirstResizeController struct {
	*fakeSessionController
	calls    atomic.Int32
	inResize chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (c *gatedFirstResizeController) open() { c.once.Do(func() { close(c.release) }) }

func (c *gatedFirstResizeController) SetWindowSizeContext(ctx context.Context, cols, rows int) error {
	if c.calls.Add(1) == 1 {
		close(c.inResize)
		select {
		case <-c.release:
		case <-ctx.Done():
		}
	}
	return c.fakeSessionController.SetWindowSizeContext(ctx, cols, rows)
}

func newIdleRig(t *testing.T) (*streamhub.StreamHub, *gatedFirstResizeController) {
	t.Helper()
	ctrl := &gatedFirstResizeController{fakeSessionController: newFakeSessionController(), inResize: make(chan struct{}), release: make(chan struct{})}
	hub := streamhub.NewStreamHub("idle", ctrl,
		streamhub.WithTeardownGrace(time.Hour),
		streamhub.WithResizeSettleDelay(time.Millisecond),
		streamhub.WithQuiescenceTimeout(time.Millisecond),
		streamhub.WithQuiescenceQuietPeriod(time.Millisecond))
	t.Cleanup(func() { _ = hub.ForceTeardown() })
	// Registered after the teardown cleanup, so LIFO opens the gate before the hub is torn down.
	t.Cleanup(ctrl.open)
	return hub, ctrl
}

func idleSize(t *testing.T, cols, rows int) streamhub.TerminalSize {
	t.Helper()
	size, err := streamhub.NewTerminalSize(cols, rows)
	require.NoError(t, err)
	return size
}

// A viewer that attaches while the throwaway vote is applying must end up at its own size: its vote
// may only be counted after the throwaway has left, or the pane stays at min(throwaway, viewer).
func TestSizeIdleHub_should_NotMinTheViewersVoteWithTheThrowawayOne(t *testing.T) {
	t.Parallel()
	hub, ctrl := newIdleRig(t)
	sink := streamhub.NewMemoryTransport()
	prewarmDone := make(chan bool, 1)
	go func() {
		prewarmDone <- hub.SizeIdleHub(context.Background(), idleSize(t, 80, 24), streamhub.NewMemoryTransport())
	}()
	<-ctrl.inResize // the throwaway's resize is in flight, the apply lock held

	viewer := hub.AttachSubscriber(sink, streamhub.SubscriberCapability{CanResize: true})
	viewerDone := make(chan struct{})
	go func() {
		defer close(viewerDone)
		hub.RequestResize(context.Background(), viewer, idleSize(t, 120, 40))
	}()
	ctrl.open()

	require.True(t, <-prewarmDone)
	<-viewerDone
	assert.Equal(t, idleSize(t, 120, 40), hub.NegotiatedSize(), "the viewer's size, not min(80x24, 120x40)")
	ctrl.mu.Lock()
	last := ctrl.lastResize
	ctrl.mu.Unlock()
	assert.Equal(t, [2]int{120, 40}, last, "the pane itself is at the viewer's size")
	assert.Equal(t, 1, hub.SubscriberCount(), "the throwaway left")
}

func TestSizeIdleHub_should_VoteNothing_When_AViewerIsAlreadyAttached(t *testing.T) {
	t.Parallel()
	hub, ctrl := newIdleRig(t)
	hub.AttachSubscriber(streamhub.NewMemoryTransport(), streamhub.SubscriberCapability{})

	assert.False(t, hub.SizeIdleHub(context.Background(), idleSize(t, 80, 24), streamhub.NewMemoryTransport()))

	assert.Zero(t, ctrl.calls.Load(), "no pane resize")
	assert.Zero(t, hub.NegotiatedSize())
	assert.Equal(t, 1, hub.SubscriberCount(), "the throwaway left")
}

func TestSizeIdleHub_should_LeaveSizeNegotiatedAndNoSubscriber_When_TheHubIsIdle(t *testing.T) {
	t.Parallel()
	hub, ctrl := newIdleRig(t)
	ctrl.open()

	require.True(t, hub.SizeIdleHub(context.Background(), idleSize(t, 80, 24), streamhub.NewMemoryTransport()))

	assert.Equal(t, idleSize(t, 80, 24), hub.NegotiatedSize())
	assert.Zero(t, hub.SubscriberCount())
}

// A prewarm cut short mid-resize leaves the pane at an unknown size, so the size it recorded must not
// satisfy a viewer who votes the same size afterwards: the viewer's vote has to resize the pane.
func TestSizeIdleHub_should_ForgetTheSize_When_TheContextEndsMidResize_AndAViewerVotesTheSame(t *testing.T) {
	t.Parallel()
	hub, ctrl := newIdleRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	prewarmDone := make(chan struct{})
	go func() {
		defer close(prewarmDone)
		hub.SizeIdleHub(ctx, idleSize(t, 120, 40), streamhub.NewMemoryTransport())
	}()
	<-ctrl.inResize

	viewer := hub.AttachSubscriber(streamhub.NewMemoryTransport(), streamhub.SubscriberCapability{CanResize: true})
	viewerDone := make(chan struct{})
	go func() {
		defer close(viewerDone)
		hub.RequestResize(context.Background(), viewer, idleSize(t, 120, 40))
	}()
	cancel() // the first (nudge) resize returns on the cancelled context
	<-prewarmDone
	<-viewerDone

	assert.Equal(t, idleSize(t, 120, 40), hub.NegotiatedSize())
	assert.Greater(t, ctrl.calls.Load(), int32(1), "the viewer's same-size vote must resize the pane, not be taken as already satisfied")
}

// Once the caller's context has ended, the hub must not start the second (real-size) pane resize.
func TestApplyNegotiatedSize_should_NotStartAnotherPaneResize_When_TheCallerIsGone(t *testing.T) {
	t.Parallel()
	hub, ctrl := newIdleRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done := make(chan struct{})
	go func() {
		defer close(done)
		hub.SizeIdleHub(ctx, idleSize(t, 120, 40), streamhub.NewMemoryTransport())
	}()
	<-ctrl.inResize
	cancel()
	<-done

	assert.Equal(t, int32(1), ctrl.calls.Load(), "only the nudge reached the pane")
}
