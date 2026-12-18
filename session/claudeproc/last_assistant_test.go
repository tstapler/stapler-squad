package claudeproc

import (
	"path/filepath"
	"testing"
)

func TestLastAssistantText_should_ReturnNewestAssistantText_When_ToolTurnsFollow(t *testing.T) {
	t.Parallel()
	p := writeJSONL(t,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"old reply"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Fixed it. Want me to open a PR?"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","name":"Bash"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
	)
	if got := LastAssistantText(p); got != "Fixed it. Want me to open a PR?" {
		t.Fatalf("got %q", got)
	}
}

func TestLastAssistantText_should_ReturnEmpty_When_FileMissingOrNoAssistant(t *testing.T) {
	t.Parallel()
	if got := LastAssistantText(filepath.Join(t.TempDir(), "nope.jsonl")); got != "" {
		t.Fatalf("missing file: got %q", got)
	}
	p := writeJSONL(t, `{"type":"user","message":{"role":"user","content":"hi"}}`)
	if got := LastAssistantText(p); got != "" {
		t.Fatalf("no assistant: got %q", got)
	}
}

func TestConversationFilePath_should_RejectTraversal_And_EncodeWorkspace(t *testing.T) {
	t.Parallel()
	if got := ConversationFilePath("/h", "/w/a.b", "../../etc/x"); got != "" {
		t.Fatalf("traversal accepted: %q", got)
	}
	if got := ConversationFilePath("/h", "", "abc"); got != "" {
		t.Fatalf("empty workspace accepted: %q", got)
	}
	want := filepath.Join("/h", ".claude", "projects", "-w-a-b", "abc-1.jsonl")
	if got := ConversationFilePath("/h", "/w/a.b", "abc-1"); got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
