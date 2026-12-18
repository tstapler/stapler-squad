package session

import (
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/session/queue"
)

func TestResolveLastMessage_should_CarryForward_When_SameReasonPriorWasChecked(t *testing.T) {
	t.Parallel()
	prior := &queue.ReviewItem{Reason: queue.ReasonIdle, LastMessage: "kept", LastMessageChecked: true}
	item := &queue.ReviewItem{Reason: queue.ReasonIdle}
	resolveLastMessage(item, prior, nil) // a nil instance proves no transcript lookup ran
	if item.LastMessage != "kept" || !item.LastMessageChecked {
		t.Fatalf("got %q checked=%v", item.LastMessage, item.LastMessageChecked)
	}
}

func TestResolveLastMessage_should_Skip_When_ReasonHasNoMessage(t *testing.T) {
	t.Parallel()
	item := &queue.ReviewItem{Reason: queue.ReasonApprovalPending}
	resolveLastMessage(item, nil, nil)
	if item.LastMessage != "" || item.LastMessageChecked {
		t.Fatalf("approval row must not look up a message: %+v", item)
	}
}

func TestWantsLastMessage_should_CoverIdleCompleteAndQuestionReasons(t *testing.T) {
	t.Parallel()
	for _, r := range []queue.AttentionReason{queue.ReasonIdle, queue.ReasonIdleTimeout, queue.ReasonTaskComplete, queue.ReasonInputRequired, queue.ReasonWaitingForUser} {
		if !wantsLastMessage(r) {
			t.Errorf("%s should want a message", r)
		}
	}
	for _, r := range []queue.AttentionReason{queue.ReasonStale, queue.ReasonErrorState, queue.ReasonApprovalPending} {
		if wantsLastMessage(r) {
			t.Errorf("%s should not", r)
		}
	}
}

func TestTailRunes_should_KeepTheEndAndDropTheLeadingPartialWord(t *testing.T) {
	t.Parallel()
	if got := tailRunes("héllo wörld END", 8); got != " END" {
		t.Fatalf("partial word kept: got %q", got)
	}
	if got := tailRunes("short", 8); got != "short" {
		t.Fatalf("got %q", got)
	}
	if got := tailRunes(strings.Repeat("é", 10), 4); got != "éééé" {
		t.Fatalf("no-space tail: got %q", got)
	}
}
