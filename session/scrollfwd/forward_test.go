package scrollfwd

import (
	"context"
	"errors"
	"testing"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/streamhub"
)

func TestWaitForRedrawQuiescence_should_ReturnSettledContent_When_TwoConsecutivePollsMatch(t *testing.T) {
	seq := []string{"partial-a", "partial-b", "settled", "settled"}
	idx := 0
	paneContent := func() (string, error) {
		v := seq[idx]
		if idx < len(seq)-1 {
			idx++
		}
		return v, nil
	}

	start := time.Now()
	content, deadlineExceeded, err := waitForRedrawQuiescence(context.Background(), paneContent, 10*time.Millisecond, 2*time.Second)
	elapsed := time.Since(start)

	if err != nil {
		t.Fatalf("waitForRedrawQuiescence() returned unexpected error: %v", err)
	}
	if deadlineExceeded {
		t.Fatalf("deadlineExceeded = true, want false")
	}
	if content != "settled" {
		t.Fatalf("content = %q, want %q", content, "settled")
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("waitForRedrawQuiescence waited out the full deadline (%v) instead of returning once polls matched", elapsed)
	}
}

func TestWaitForRedrawQuiescence_should_ReturnErrorImmediately_When_PaneContentPollFails(t *testing.T) {
	pollErr := errors.New("fake: pane content poll failed")
	calls := 0
	paneContent := func() (string, error) {
		calls++
		return "", pollErr
	}

	_, deadlineExceeded, err := waitForRedrawQuiescence(context.Background(), paneContent, 10*time.Millisecond, time.Second)
	if err == nil {
		t.Fatalf("waitForRedrawQuiescence() returned nil error, want the forced poll error")
	}
	if !errors.Is(err, pollErr) {
		t.Fatalf("waitForRedrawQuiescence() error = %v, want it to wrap %v", err, pollErr)
	}
	if deadlineExceeded {
		t.Fatalf("deadlineExceeded = true, want false (a poll error is not a deadline-exceeded case)")
	}
	if calls != 1 {
		t.Fatalf("paneContent was called %d times, want exactly 1 (no retry on error)", calls)
	}
}

func TestWaitForRedrawQuiescence_should_ReturnLastSeenContentWithDeadlineExceeded_When_ContentNeverStabilizes(t *testing.T) {
	call := 0
	paneContent := func() (string, error) {
		call++
		return "content-" + time.Now().String() + "-" + string(rune('a'+call%26)), nil
	}

	content, deadlineExceeded, err := waitForRedrawQuiescence(context.Background(), paneContent, 20*time.Millisecond, 150*time.Millisecond)
	if err != nil {
		t.Fatalf("waitForRedrawQuiescence() returned unexpected error: %v", err)
	}
	if !deadlineExceeded {
		t.Fatalf("deadlineExceeded = false, want true")
	}
	if content == "" {
		t.Fatalf("content = %q, want the last-seen (non-empty) content, not an empty capture", content)
	}
}

func TestForwardScroll_should_CaptureViaNativeScrollbackDelegate_When_AdapterDeclaresThatMode(t *testing.T) {
	t.Parallel()
	host := &fakeHost{scrollback: "native scrollback dump"}

	outcome, blockedReason, content, err := New(&State{}, host).captureViaNativeScrollbackDelegate()

	if err != nil {
		t.Fatalf("captureViaNativeScrollbackDelegate() returned unexpected error: %v", err)
	}
	if outcome != sessionv1.ScrollForwardOutcome_DELIVERED {
		t.Fatalf("outcome = %v, want DELIVERED", outcome)
	}
	if blockedReason != sessionv1.ScrollBlockedReason_SCROLL_BLOCKED_REASON_UNSPECIFIED {
		t.Fatalf("blockedReason = %v, want unspecified", blockedReason)
	}
	if string(content) != "native scrollback dump" {
		t.Fatalf("content = %q, want %q", content, "native scrollback dump")
	}
	if len(host.scrollbackCalls) != 1 || host.scrollbackCalls[0] != "-1000,-1" {
		t.Fatalf("scrollback calls = %v, want exactly [-1000,-1]", host.scrollbackCalls)
	}
}

func TestForwardScroll_should_ReleaseTheLease_When_AForwardCompletes(t *testing.T) {
	t.Parallel()
	host := &fakeHost{program: "claude", altScreen: true, captureSeq: []string{"a"}}
	scroll := New(&State{}, host)

	first, _, _, err := scroll.ForwardScroll(context.Background(), 1, nil)
	if err != nil || first != sessionv1.ScrollForwardOutcome_DELIVERED {
		t.Fatalf("first ForwardScroll() = %v, %v, want DELIVERED, nil", first, err)
	}
	second, reason, _, err := scroll.ForwardScroll(context.Background(), 1, nil)

	if err != nil || second != sessionv1.ScrollForwardOutcome_AT_TOP || reason == sessionv1.ScrollBlockedReason_LEASE_CONTENTION {
		t.Fatalf("second ForwardScroll() = %v, %v, %v, want AT_TOP (identical capture) and a released lease", second, reason, err)
	}
}

// fakeResizeCapableController drives StreamHub.RequestResize quickly: SubscribeControlModeUpdates
// never sends, so the resize settles through the hub's short quiescence timeout.
type fakeResizeCapableController struct{}

func (fakeResizeCapableController) SetWindowSizeContext(context.Context, int, int) error { return nil }
func (fakeResizeCapableController) ResizePTY(int, int) error                             { return nil }
func (fakeResizeCapableController) CapturePaneContentRawContext(context.Context) (streamhub.RawPaneContent, error) {
	return streamhub.RawPaneContent("resized pane"), nil
}
func (fakeResizeCapableController) GetPaneCursorPosition() (int, int, error) { return 0, 0, nil }
func (fakeResizeCapableController) StartControlMode() error                  { return nil }
func (fakeResizeCapableController) StopControlMode() error                   { return nil }
func (fakeResizeCapableController) SubscribeControlModeUpdates() (string, <-chan []byte) {
	return "fake-sub", make(chan []byte)
}
func (fakeResizeCapableController) UnsubscribeControlModeUpdates(string) {}

func newLeafTestHub(t *testing.T) *streamhub.StreamHub {
	t.Helper()
	hub := streamhub.NewStreamHub(t.Name(), fakeResizeCapableController{},
		streamhub.WithTeardownGrace(time.Hour),
		streamhub.WithQuiescenceTimeout(20*time.Millisecond),
		streamhub.WithQuiescenceQuietPeriod(5*time.Millisecond),
	)
	t.Cleanup(func() { _ = hub.ForceTeardown() })
	return hub
}

// assertLeaseAndBarrierReleased fails if a returned ForwardScroll left the lease held or the hub's
// attach barrier closed: the next forward must not see LEASE_CONTENTION and an attach must not block.
func assertLeaseAndBarrierReleased(t *testing.T, scroll Scroll, hub *streamhub.StreamHub) {
	t.Helper()
	if _, reason, _, _ := scroll.ForwardScroll(context.Background(), 1, nil); reason == sessionv1.ScrollBlockedReason_LEASE_CONTENTION {
		t.Fatalf("scroll lease still held after ForwardScroll returned")
	}
	attached := make(chan struct{})
	go func() {
		hub.AttachSubscriber(streamhub.NewMemoryTransport(), streamhub.SubscriberCapability{})
		close(attached)
	}()
	select {
	case <-attached:
	case <-time.After(time.Second):
		t.Fatalf("hub.AttachSubscriber blocked after ForwardScroll returned: the attach barrier was not released")
	}
}

func assertZeroForwardResult(t *testing.T, outcome sessionv1.ScrollForwardOutcome, reason sessionv1.ScrollBlockedReason, content []byte) {
	t.Helper()
	if outcome != 0 || reason != 0 || content != nil {
		t.Fatalf("error path returned (%v, %v, %v), want all zero values", outcome, reason, content)
	}
}

func TestForwardScroll_should_ReleaseLeaseAndBarrier_When_SendErrors(t *testing.T) {
	t.Parallel()
	sendErr := errors.New("fake: send failed")
	host := &fakeHost{program: "claude", altScreen: true, sendErr: sendErr, captureSeq: []string{"a"}}
	scroll := New(&State{}, host)
	hub := newLeafTestHub(t)

	outcome, reason, content, err := scroll.ForwardScroll(context.Background(), 1, hub)

	if !errors.Is(err, sendErr) {
		t.Fatalf("ForwardScroll() error = %v, want it to wrap %v", err, sendErr)
	}
	assertZeroForwardResult(t, outcome, reason, content)
	assertLeaseAndBarrierReleased(t, scroll, hub)
}

func TestForwardScroll_should_ReleaseLeaseAndBarrier_When_CaptureErrors(t *testing.T) {
	t.Parallel()
	captureErr := errors.New("fake: capture failed")
	host := &fakeHost{program: "claude", altScreen: true, captureErr: captureErr, captureSeq: []string{"a"}}
	scroll := New(&State{}, host)
	hub := newLeafTestHub(t)

	outcome, reason, content, err := scroll.ForwardScroll(context.Background(), 1, hub)

	if !errors.Is(err, captureErr) {
		t.Fatalf("ForwardScroll() error = %v, want it to wrap %v", err, captureErr)
	}
	assertZeroForwardResult(t, outcome, reason, content)
	assertLeaseAndBarrierReleased(t, scroll, hub)
}

// A resize does not take the attach barrier, so one can complete while the capture is in flight;
// the before/after diff would then misread a reflow as scrolled content and must be discarded.
func TestForwardScroll_should_DiscardOutcomeAndRelease_When_ResizeRacesCaptureWindow(t *testing.T) {
	t.Parallel()
	block := &captureBlock{started: make(chan struct{}), release: make(chan struct{})}
	host := &fakeHost{program: "claude", altScreen: true, captureSeq: []string{"a"}, blockCapture: block}
	scroll := New(&State{}, host)
	hub := newLeafTestHub(t)
	resizeSub := hub.AttachSubscriber(streamhub.NewMemoryTransport(), streamhub.SubscriberCapability{CanResize: true})

	type result struct {
		outcome sessionv1.ScrollForwardOutcome
		reason  sessionv1.ScrollBlockedReason
		content []byte
		err     error
	}
	done := make(chan result, 1)
	go func() {
		var r result
		r.outcome, r.reason, r.content, r.err = scroll.ForwardScroll(context.Background(), 1, hub)
		done <- r
	}()
	select {
	case <-block.started:
	case <-time.After(2 * time.Second):
		t.Fatalf("ForwardScroll never reached its capture wait")
	}
	size, err := streamhub.NewTerminalSize(100, 30)
	if err != nil {
		t.Fatalf("NewTerminalSize() returned unexpected error: %v", err)
	}
	hub.RequestResize(context.Background(), resizeSub, size)
	close(block.release)

	var r result
	select {
	case r = <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("ForwardScroll never returned after its capture was released")
	}
	if !errors.Is(r.err, ErrScrollForwardResizeRaced) {
		t.Fatalf("ForwardScroll() error = %v, want it to wrap ErrScrollForwardResizeRaced", r.err)
	}
	assertZeroForwardResult(t, r.outcome, r.reason, r.content)
	assertLeaseAndBarrierReleased(t, scroll, hub)
}
