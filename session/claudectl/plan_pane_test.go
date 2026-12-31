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
	entry := *cc.statusCache.Load()
	require.False(t, entry.recheckAt.IsZero())
	entry.recheckAt = time.Now().Add(-time.Millisecond)
	cc.statusCache.Store(&entry)

	_, desc, _, _ = cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.PlanReviewContext, desc)
	assert.True(t, cc.statusCache.Load().recheckAt.IsZero())
}

func TestPlanReview_Controller_IgnoresOtherPrograms(t *testing.T) {
	t.Parallel()
	cc, _ := newPlanController(t, "aider", planTestdata(t, "claude_plan_review_idle.txt"))
	_, desc := cc.GetCurrentStatus()
	assert.NotEqual(t, detection.PlanReviewContext, desc)
}
