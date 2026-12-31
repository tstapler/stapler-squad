package claudectl

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
)

func planTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../detection/testdata/" + name)
	require.NoError(t, err)
	return string(b)
}

// newPlanController feeds the raw PTY stream to the controller and the rendered screen to
// Preview(), which is how a live session sees the plan pane.
func newPlanController(t *testing.T, program, screen string) (*ClaudeController, *mockInstance) {
	t.Helper()
	cc, inst := newControllerWithMock(planTestdata(t, "claude_plan_review_idle_stream.bin"))
	inst.program, inst.preview = program, screen
	return cc, inst
}

func TestPlanReview_Controller_InputRequiredFromRenderedScreen(t *testing.T) {
	t.Parallel()
	screen := planTestdata(t, "claude_plan_review_idle.txt")

	cc, _ := newPlanController(t, "claude", screen)
	status, desc := cc.GetCurrentStatus()
	assert.Equal(t, detection.StatusInputRequired, status)
	assert.Equal(t, detection.PlanReviewContext, desc)

	cc, _ = newPlanController(t, "claude", screen)
	status, desc, _, _ = cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.StatusInputRequired, status)
	assert.Equal(t, detection.PlanReviewContext, desc)
}

func TestPlanReview_Controller_WorkingScreenIsExecuting(t *testing.T) {
	t.Parallel()
	cc, _ := newPlanController(t, "claude", planTestdata(t, "claude_plan_review_working.txt"))
	status, _, _, _ := cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.StatusExecuting, status)
}

func TestPlanReview_Controller_RechecksScreenOnceAfterSettle(t *testing.T) {
	t.Parallel()
	// The first capture predates the final paint; the tail then never changes.
	cc, inst := newPlanController(t, "claude", planTestdata(t, "claude_plan_review_closed.txt"))
	_, desc, _, _ := cc.GetStatusAndIdleInfo()
	require.NotEqual(t, detection.PlanReviewContext, desc)

	inst.preview = planTestdata(t, "claude_plan_review_idle.txt")
	require.False(t, cc.statusCache.Load().recheckAt.IsZero())
	later := time.Now().Add(planSettleDelay)
	cc.now = func() time.Time { return later }

	_, desc, _, _ = cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.PlanReviewContext, desc)
	assert.True(t, cc.statusCache.Load().recheckAt.IsZero())
}

// A recompute of the same tail before the deadline must not cancel the settle recheck.
func TestPlanReview_Controller_EarlyRecomputeKeepsTheRecheck(t *testing.T) {
	t.Parallel()
	cc, inst := newPlanController(t, "claude", planTestdata(t, "claude_plan_review_closed.txt"))
	clock := time.Now()
	cc.now = func() time.Time { return clock }
	cc.GetStatusAndIdleInfo()
	want := cc.statusCache.Load().recheckAt

	clock = clock.Add(planSettleDelay / 2)
	entry := *cc.statusCache.Load()
	entry.oscContributed = true // a stale OSC result is what forces an early recompute
	cc.statusCache.Store(&entry)
	cc.idleDetector.Load().InitializeFromTimestamp(time.Now().Add(-time.Hour))
	cc.GetCurrentStatus()
	require.Equal(t, int32(2), inst.previews.Load(), "recomputed")
	assert.Equal(t, want, cc.statusCache.Load().recheckAt)

	inst.preview = planTestdata(t, "claude_plan_review_idle.txt")
	clock = clock.Add(planSettleDelay)
	_, desc := cc.GetCurrentStatus()
	assert.Equal(t, detection.PlanReviewContext, desc)
}

// The capture can block, and a busy OSC title already decides the answer.
func TestPlanReview_Controller_BusyTitleSkipsTheCapture(t *testing.T) {
	t.Parallel()
	for name, get := range map[string]func(*ClaudeController) detection.DetectedStatus{
		"status":          func(cc *ClaudeController) detection.DetectedStatus { s, _ := cc.GetCurrentStatus(); return s },
		"status and idle": func(cc *ClaudeController) detection.DetectedStatus { s, _, _, _ := cc.GetStatusAndIdleInfo(); return s },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cc, inst := newControllerWithMock("working\n\x1b]0;⠂ task\x07")
			inst.program = "claude"
			cc.started.Store(true)
			assert.Equal(t, detection.StatusExecuting, get(cc))
			assert.Zero(t, inst.previews.Load())
		})
	}
}

func TestPlanReview_Controller_IgnoresOtherPrograms(t *testing.T) {
	t.Parallel()
	cc, _ := newPlanController(t, "aider", planTestdata(t, "claude_plan_review_idle.txt"))
	_, desc := cc.GetCurrentStatus()
	assert.NotEqual(t, detection.PlanReviewContext, desc)
}
