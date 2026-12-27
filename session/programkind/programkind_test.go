package programkind_test

import (
	"testing"

	"github.com/tstapler/stapler-squad/session/programkind"
)

func TestIsClaude(t *testing.T) {
	t.Parallel()
	cases := []struct {
		program string
		want    bool
	}{
		{"claude", true},
		{"/usr/local/bin/claude", true},
		{"env -u SOME_VAR claude", true}, // env wrapper — second token matches
		{"env claude --flag", true},      // env prefix
		{"claude-squad", false},          // basename is "claude-squad", not "claude"
		{"myclaudeapp", false},           // basename contains "claude" but is not "claude"
		{"/claude/bin/aider", false},     // "claude" is a directory component, not the binary
		{"aider", false},
		{"", false},
		{"Claude", false}, // case-sensitive: capital C does not match
		{"CLAUDE", false},
	}
	for _, tc := range cases {
		t.Run(tc.program, func(t *testing.T) {
			t.Parallel()
			got := programkind.IsClaude(tc.program)
			if got != tc.want {
				t.Errorf("isClaude(%q) = %v, want %v", tc.program, got, tc.want)
			}
		})
	}
}

func TestIsPi(t *testing.T) {
	t.Parallel()
	cases := []struct {
		program string
		want    bool
	}{
		{"pi", true},
		{"/usr/local/bin/pi", true},
		{"pi --model x", true},
		{"pipenv run pi-helper", false}, // basename of first token is "pipenv", not "pi"
		{"mypi", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Run(tc.program, func(t *testing.T) {
			t.Parallel()
			got := programkind.IsPi(tc.program)
			if got != tc.want {
				t.Errorf("IsPi(%q) = %v, want %v", tc.program, got, tc.want)
			}
		})
	}
}

func TestYoloFlagFor_should_ReturnDangerouslySkipPermissions_When_ProgramIsClaude(t *testing.T) {
	t.Parallel()
	if got := programkind.YoloFlagFor("claude"); got != "--dangerously-skip-permissions" {
		t.Errorf("yoloFlagFor(%q) = %q, want --dangerously-skip-permissions", "claude", got)
	}
}

func TestYoloFlagFor_should_ReturnYesAlways_When_ProgramIsAider(t *testing.T) {
	t.Parallel()
	if got := programkind.YoloFlagFor("aider --model ollama_chat/gemma3:1b"); got != "--yes-always" {
		t.Errorf("yoloFlagFor(...) = %q, want --yes-always", got)
	}
}

func TestYoloFlagFor_should_ReturnEmpty_When_ProgramUnsupported(t *testing.T) {
	t.Parallel()
	if got := programkind.YoloFlagFor("codex"); got != "" {
		t.Errorf("yoloFlagFor(%q) = %q, want empty", "codex", got)
	}
}

func TestAutoApproveSupported_should_ReturnFalse_When_ProgramUnsupported(t *testing.T) {
	t.Parallel()
	if programkind.AutoApproveSupported("codex") {
		t.Error("AutoApproveSupported(\"codex\") = true, want false")
	}
}

func TestSubstringPredicates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		program               string
		opencode, agy, gemini bool
	}{
		{"opencode", true, false, false},
		{"agy", false, true, false},
		{"/usr/local/bin/antigravity", false, true, false},
		{"gemini", false, false, true},
		{"gemini-antigravity", false, true, false},
		{"claude", false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.program, func(t *testing.T) {
			t.Parallel()
			if got := programkind.IsOpencode(tc.program); got != tc.opencode {
				t.Errorf("IsOpencode(%q) = %v, want %v", tc.program, got, tc.opencode)
			}
			if got := programkind.IsAgy(tc.program); got != tc.agy {
				t.Errorf("IsAgy(%q) = %v, want %v", tc.program, got, tc.agy)
			}
			if got := programkind.IsGemini(tc.program); got != tc.gemini {
				t.Errorf("IsGemini(%q) = %v, want %v", tc.program, got, tc.gemini)
			}
		})
	}
}
