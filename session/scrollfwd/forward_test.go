package scrollfwd

import (
	"context"
	"errors"
	"testing"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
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
