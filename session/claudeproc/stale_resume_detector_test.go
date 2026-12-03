package claudeproc

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestIsStaleResumeExit(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		program, output string
		want            bool
	}{
		"claude, coloured":              {"claude", "\x1b[31mNo conversation found\x1b[0m with session ID: x", true},
		"claude, OSC title between":     {"claude", "session \x1b]0;t\x07expired", true},
		"claude ignores other wording":  {"claude", "trajectory not found", false},
		"antigravity":                   {"antigravity", "trajectory not found", true},
		"opencode":                      {"opencode", "failed to load session", true},
		"gemini":                        {"gemini", "conversation not found", true},
		"pi":                            {"pi", "unknown session id", true},
		"unknown program uses fallback": {"aider", "No conversation found", true},
		"no output":                     {"claude", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, IsStaleResumeExit(tc.program, []byte(tc.output)))
		})
	}
}
