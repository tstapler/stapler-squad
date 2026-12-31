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
