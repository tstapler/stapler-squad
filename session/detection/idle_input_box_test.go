package detection

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	boxRule   = "\x1b[38;5;244m────────────────────"
	boxFooter = "\x1b[39m  \x1b[38;5;220m⏵⏵ auto mode on\x1b[38;5;248m (shift+tab to cycle) · ← 2 agents\x1b[39m"
)

// screenWith builds the layout captured from a live Claude Code pane.
func screenWith(above, prompt string, footer ...string) string {
	if len(footer) == 0 {
		footer = []string{boxFooter}
	}
	lines := make([]string, 0, 4+len(footer))
	lines = append(lines, above, boxRule, prompt, boxRule)
	return strings.Join(append(lines, footer...), "\n") + "\n\n\n"
}

func TestIsIdleClaudeInputBox(t *testing.T) {
	t.Parallel()
	const empty = "\x1b[39m❯\u00a0"
	const done = "\x1b[2m✻ Baked for 6m 7s · done 10:19 AM\x1b[0m"
	for name, tc := range map[string]struct {
		screen string
		want   bool
	}{
		"empty prompt":                      {screenWith(done, empty), true},
		"old style > prompt":                {screenWith(done, ">", "? for shortcuts"), true},
		"dim placeholder":                   {screenWith(done, empty+"\x1b[2mcheck the service log\x1b[0m"), true},
		"cursor on placeholder":             {screenWith(done, empty+"\x1b[7mc\x1b[0;2montinue\x1b[0m"), true},
		"lone cursor cell":                  {screenWith(done, empty+"\x1b[7m \x1b[0m"), true},
		"spinner far above the box":         {screenWith("✶ Pondering…"+strings.Repeat("\nline", 20), empty), true},
		"half-typed draft, accept edits":    {screenWith(done, empty+"half typed", "  ⏵⏵ accept edits on (shift+tab to cycle)"), false},
		"half-typed draft, shortcuts":       {screenWith(done, empty+"half typed", "  ? for shortcuts"), false},
		"colour 2 text is not dim":          {screenWith(done, empty+"\x1b[38;5;2mtyped"), false},
		"one-letter draft under the cursor": {screenWith(done, empty+"\x1b[7ma\x1b[27m"), false},
		"bash mode":                         {screenWith(done, "! rm -rf build", "  ! for bash mode · ? for shortcuts"), false},
		"empty bash mode":                   {screenWith(done, "!", "  ! for bash mode"), false},
		"multi-line draft":                  {screenWith(done, empty+"one\n  two"), false},
		"shell under stale marker":          {done + "\nuser@host ~/repo $ \n", false},
		"REPL under stale marker":           {done + "\n>>> \n", false},
		"shell below a stale box":           {screenWith(done, empty, boxFooter, "user@host ~ $"), false},
		"unknown text below the box":        {screenWith(done, empty, "something else"), false},
		"no box, only a footer":             {done + "\n❯ \n  ? for shortcuts", false},
		"spinner above empty prompt":        {screenWith("✶ Pondering… (12s)", empty), false},
		"spinner with esc to interrupt":     {screenWith("* Moonwalking… (4m 18s)", empty), false},
		"esc to interrupt in footer":        {screenWith(done, empty, boxFooter+" · esc to interrupt"), false},
		"permission dialog": {done + "\n Bash(ls)\n\n   Allow this command to run?\n\n ❯ 1. Yes, allow once\n" +
			"   2. Yes, allow for this session\n", false},
		"AskUserQuestion dialog": {boxRule + "\n ☐ Scope\n\nWhich one?\n\n❯ 1. Yes\n  2. No\n" + boxRule +
			"\n  Chat about this\n\nEnter to select · ↑/↓ to navigate · Esc to cancel\n", false},
		"selector above the box": {screenWith("❯ 1. Yes\n  2. No", empty), false},
		"session survey":         {screenWith("  1: Bad    2: Fine   3: Good   0: Dismiss", empty), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, IsIdleClaudeInputBox(tc.screen))
		})
	}
}
