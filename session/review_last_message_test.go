package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/session/claudeproc"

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

func TestLookupLastMessage_should_RetryLater_When_NoConversationLinked(t *testing.T) {
	t.Parallel()
	item := &queue.ReviewItem{Reason: queue.ReasonIdle, LastMessageChecked: true}
	lookupLastMessage(item, t.TempDir(), "/w", "")
	if item.LastMessageChecked {
		t.Fatal("an unlinked conversation must stay unchecked so a later poll retries")
	}
}

func writeTranscript(t *testing.T, home, workspace, uuid, text string, mtime time.Time) {
	t.Helper()
	p := claudeproc.ConversationFilePath(home, workspace, uuid)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"` + text + `"}]}}` + "\n"
	if err := os.WriteFile(p, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestLookupLastMessage_should_ReadTranscript_When_Fresh_And_SkipWhenStale(t *testing.T) {
	t.Parallel()
	home, now := t.TempDir(), time.Now()
	writeTranscript(t, home, "/w", "u-1", "all done", now)
	item := &queue.ReviewItem{Reason: queue.ReasonIdle, LastActivity: now}
	lookupLastMessage(item, home, "/w", "u-1")
	if item.LastMessage != "all done" {
		t.Fatalf("fresh transcript not read: %q", item.LastMessage)
	}

	writeTranscript(t, home, "/w", "u-2", "previous turn", now.Add(-10*time.Minute))
	stale := &queue.ReviewItem{Reason: queue.ReasonIdle, LastActivity: now, LastMessageChecked: true}
	lookupLastMessage(stale, home, "/w", "u-2")
	if stale.LastMessage != "" || stale.LastMessageChecked {
		t.Fatalf("stale transcript must show nothing and be retried: %+v", stale)
	}
}
