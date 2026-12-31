package detection

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Fixtures are sanitized `tmux capture-pane` frames of Claude Code 2.1.358.
func planFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name + ".txt")
	require.NoError(t, err)
	return string(b)
}

func detectScreen(t *testing.T, screen string) (DetectedStatus, string) {
	t.Helper()
	return NewStatusDetector().DetectWithContextFromLines(strings.Split(screen, "\n"))
}

func TestPlanReview_IdleFixtures_InputRequired(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"idle", "idle_narrow", "focused", "commenting"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, context := detectScreen(t, planFixture(t, "claude_plan_review_"+name))
			assert.Equal(t, StatusInputRequired, status)
			assert.Equal(t, PlanReviewContext, context)
		})
	}
}

func TestPlanReview_PaneTextDoesNotDecideStatus(t *testing.T) {
	t.Parallel()
	screen := planFixture(t, "claude_plan_review_idle")
	for _, text := range []string{"press esc to interrupt", "Error: boom", "Do you want to proceed?"} {
		require.Contains(t, screen, "│   "+text, "fixture must carry %q in the pane", text)
	}
	status, context := detectScreen(t, screen)
	assert.Equal(t, StatusInputRequired, status)
	assert.Equal(t, PlanReviewContext, context)
}

func TestPlanReview_ColoredCapture_InputRequired(t *testing.T) {
	t.Parallel()
	screen := strings.ReplaceAll(planFixture(t, "claude_plan_review_idle"), "[ Start ]  ", "\x1b[1m[ Start ]  \x1b[22;38;5;248m")
	status, _ := detectScreen(t, strings.ReplaceAll(screen, "\n", "\x1b[39m\n"))
	assert.Equal(t, StatusInputRequired, status)
}

func TestPlanReview_WorkingFixtures_StayExecuting(t *testing.T) {
	t.Parallel()
	wide := planFixture(t, "claude_plan_review_working")
	narrow := planFixture(t, "claude_plan_review_working_narrow")
	const hint = "esc to interrupt · ← 2 agents"
	require.Contains(t, wide, hint)
	for name, screen := range map[string]string{
		"wide":                  wide,
		"narrow":                narrow,
		"truncated footer":      strings.Replace(wide, hint, "esc to int…", 1),
		"footer hint cut off":   strings.Replace(wide, hint, "← 2 age…", 1),
		"narrow, hint cut off":  strings.Replace(narrow, hint, "← 2 age…", 1),
		"no spinner, hint only": strings.Replace(wide, "* Churning…", "           ", 1),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, _ := detectScreen(t, screen)
			assert.Equal(t, StatusExecuting, status)
		})
	}
}

// In the wide layout a transcript row carries pane text after the divider.
func TestPlanReview_PaneTextOnSpinnerRow_InputRequired(t *testing.T) {
	t.Parallel()
	idle := planFixture(t, "claude_plan_review_idle")
	for name, transcript := range map[string]string{
		"finished turn, truncated pane line": "✻ Baked for 33s · done 11:34 AM      │   2. Run the build and check the outpu…",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lines := strings.Split(idle, "\n")
			replaced := false
			for i, l := range lines {
				if strings.HasSuffix(l, "│   Verification") {
					lines[i], replaced = transcript, true
				}
			}
			require.True(t, replaced)
			assert.Equal(t, PlanPaneWaiting, DetectPlanPane(lines))
		})
	}
}

func TestPlanReview_TruncatedFooter_InputRequired(t *testing.T) {
	t.Parallel()
	// full is the footer text plus the padding up to the pane's right edge.
	for name, full := range map[string]string{
		"idle":        "→ to comment · esc to close",
		"idle_narrow": "→ to comment              ",
	} {
		screen := planFixture(t, "claude_plan_review_"+name)
		require.Contains(t, screen, full)
		for _, cut := range []string{"→ to comment · esc to clo…", "→ to comment · e…", "→ to comment ·…", "→ to comment…"} {
			t.Run(name+" "+cut, func(t *testing.T) {
				t.Parallel()
				pad := strings.Repeat(" ", max(0, len([]rune(full))-len([]rune(cut))))
				assert.Equal(t, PlanPaneWaiting, DetectPlanPane(strings.Split(strings.Replace(screen, full, cut+pad, 1), "\n")))
			})
		}
	}
}

func TestPlanReview_QuotedText_NotReported(t *testing.T) {
	t.Parallel()
	const rule = "────────────────────────────────────────"
	const box = rule + "\n❯ \n" + rule + "\n  ⏵⏵ auto mode on (shift+tab to cycle)"
	idle := planFixture(t, "claude_plan_review_idle")
	for name, screen := range map[string]string{
		"prose":                        "● The pane footer says → to comment\n\n" + box,
		"code block":                   "● Footer:\n\n      [ Start ]  enter to start · → to comment · esc to close\n\n" + box,
		"table cell":                   "  ┌───────┬──────────────┐\n  │ key   │ → to comment │\n  └───────┴──────────────┘\n\n" + box,
		"table row last above the box": "  │ a │ b │\n  │ key │ → to comment\n\n" + box,
		"pasted pane in scrollback":    idle + "\n● That was the old screen.\n\n✻ Worked for 3s\n\n" + box,
		"truncated footer in prose":    "● The footer says → to comment · esc to clo…\n\n" + box,
		"pane closed":                  planFixture(t, "claude_plan_review_closed"),
		"classic plan approval":        planFixture(t, "claude_plan_mode_approval"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, PlanPaneNone, DetectPlanPane(strings.Split(screen, "\n")))
			_, context := detectScreen(t, screen)
			assert.NotEqual(t, PlanReviewContext, context)
		})
	}
}

// The ExitPlanMode prompt is a different screen and was already detected.
func TestPlanReview_ClassicPlanMode_InputRequired(t *testing.T) {
	t.Parallel()
	status, _ := detectScreen(t, planFixture(t, "claude_plan_mode_approval"))
	assert.Equal(t, StatusInputRequired, status)
}

// Enter in the empty box would answer the review, so it is not an idle input box.
func TestIsIdleClaudeInputBox_PlanPaneIsNotIdle(t *testing.T) {
	t.Parallel()
	narrow, err := os.ReadFile("testdata/claude_plan_review_idle_narrow.txt")
	require.NoError(t, err)
	wide, err := os.ReadFile("testdata/claude_plan_review_idle.txt")
	require.NoError(t, err)
	truncated := strings.Replace(string(wide), "→ to comment · esc to close", "→ to comment ·…            ", 1)
	require.NotEqual(t, string(wide), truncated)
	for name, screen := range map[string]string{"narrow": string(narrow), "truncated wide": truncated} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.False(t, IsIdleClaudeInputBox(screen))
		})
	}
}
