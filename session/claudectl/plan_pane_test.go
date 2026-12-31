package claudectl

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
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

type captureResult struct {
	screen string
	err    error
}

// planLoop runs the status loop over the raw PTY stream of an idle plan review, with the
// rendered screen and the settle timer under the test's control.
type planLoop struct {
	cc     *ClaudeController
	screen atomic.Pointer[captureResult]
	settle chan time.Time
	armed  chan struct{}
	seen   chan detection.DetectedStatus
}

func newPlanLoop(t *testing.T, program string, first captureResult) *planLoop {
	t.Helper()
	cc, inst := newControllerWithMock(planTestdata(t, "claude_plan_review_idle_stream.bin"))
	p := &planLoop{
		cc:     cc,
		settle: make(chan time.Time),
		armed:  make(chan struct{}, 16),
		seen:   make(chan detection.DetectedStatus, 16),
	}
	p.screen.Store(&first)
	cc.statusCheckCh = make(chan struct{}, 1)
	inst.program = program
	inst.capture = func(context.Context) (string, error) {
		r := p.screen.Load()
		return r.screen, r.err
	}
	cc.settleAfter = func(time.Duration) <-chan time.Time {
		p.armed <- struct{}{}
		return p.settle
	}
	cc.AddStatusChangeListener(func(s detection.DetectedStatus, _ string) { p.seen <- s })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go cc.runStatusChangeLoop(ctx, done)
	t.Cleanup(func() { cancel(); receive(t, done) })
	return p
}

func receive[T any](t *testing.T, ch <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-ch:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "timed out")
	}
	return v
}

// output signals new PTY output and waits for the loop to handle it.
func (p *planLoop) output(t *testing.T) {
	t.Helper()
	p.cc.statusCheckCh <- struct{}{}
	receive(t, p.armed)
}

func (p *planLoop) fireSettle(t *testing.T) {
	t.Helper()
	select {
	case p.settle <- time.Time{}:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "no recheck is pending")
	}
}

func (p *planLoop) awaitInputRequired(t *testing.T) {
	t.Helper()
	for receive(t, p.seen) != detection.StatusInputRequired {
	}
}

func (p *planLoop) assertPlanReview(t *testing.T) {
	t.Helper()
	status, desc := p.cc.GetCurrentStatus()
	assert.Equal(t, detection.StatusInputRequired, status)
	assert.Equal(t, detection.PlanReviewContext, desc)
	status, desc, _, _ = p.cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.StatusInputRequired, status)
	assert.Equal(t, detection.PlanReviewContext, desc)
}

// A freshly attached controller reports the review as soon as the pane produces output.
func TestPlanReview_Controller_InputRequiredFromRenderedScreen(t *testing.T) {
	t.Parallel()
	p := newPlanLoop(t, "claude", captureResult{screen: planTestdata(t, "claude_plan_review_idle.txt")})
	p.output(t)
	p.awaitInputRequired(t)
	p.assertPlanReview(t)
}

func TestPlanReview_Controller_WorkingScreenIsExecuting(t *testing.T) {
	t.Parallel()
	p := newPlanLoop(t, "claude", captureResult{screen: planTestdata(t, "claude_plan_review_working.txt")})
	p.output(t)
	status, _, _, _ := p.cc.GetStatusAndIdleInfo()
	assert.Equal(t, detection.StatusExecuting, status)
}

// The first capture predates the final paint and the PTY then stays quiet: listeners still
// hear of the review.
func TestPlanReview_Controller_NotifiesListenersAfterTheSettleRecheck(t *testing.T) {
	t.Parallel()
	p := newPlanLoop(t, "claude", captureResult{screen: planTestdata(t, "claude_plan_review_closed.txt")})
	p.output(t)
	_, desc := p.cc.GetCurrentStatus()
	require.NotEqual(t, detection.PlanReviewContext, desc)

	p.screen.Store(&captureResult{screen: planTestdata(t, "claude_plan_review_idle.txt")})
	p.fireSettle(t)
	p.awaitInputRequired(t)
	p.assertPlanReview(t)
}

func TestPlanReview_Controller_FailedCaptureIsRetriedAndKeepsTheLastAnswer(t *testing.T) {
	t.Parallel()
	failed := captureResult{err: errors.New("tmux timed out")}
	p := newPlanLoop(t, "claude", failed)
	p.output(t)
	p.fireSettle(t)
	receive(t, p.armed) // the failed recheck armed another

	p.screen.Store(&captureResult{screen: planTestdata(t, "claude_plan_review_idle.txt")})
	p.fireSettle(t)
	p.awaitInputRequired(t)

	p.screen.Store(&failed)
	p.output(t)
	p.assertPlanReview(t)
}

// Read paths serve ListSessions and the review queue, so they must not run tmux.
func TestPlanReview_Controller_ReadPathsDoNotCapture(t *testing.T) {
	t.Parallel()
	cc, inst := newControllerWithMock(planTestdata(t, "claude_plan_review_idle_stream.bin"))
	inst.program = "claude"
	cc.GetCurrentStatus()
	cc.GetStatusAndIdleInfo()
	assert.Zero(t, inst.captures.Load())
}

func TestPlanReview_Controller_CancelInterruptsACapture(t *testing.T) {
	t.Parallel()
	cc, inst := newControllerWithMock("output\n")
	inst.program = "claude"
	cc.statusCheckCh = make(chan struct{}, 1)
	capturing := make(chan struct{})
	inst.capture = func(ctx context.Context) (string, error) {
		close(capturing)
		<-ctx.Done()
		return "", ctx.Err()
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go cc.runStatusChangeLoop(ctx, done)
	cc.statusCheckCh <- struct{}{}
	receive(t, capturing)
	cancel()
	receive(t, done)
}

// The capture is skipped when a busy title already decides the answer.
func TestPlanReview_Controller_BusyTitleSkipsTheCapture(t *testing.T) {
	t.Parallel()
	cc, inst := newControllerWithMock("working\n\x1b]0;⠂ task\x07")
	inst.program = "claude"
	cc.started.Store(true)
	assert.True(t, cc.refreshPlanPane(context.Background()))
	assert.Zero(t, inst.captures.Load())
}

func TestPlanReview_Controller_IgnoresOtherPrograms(t *testing.T) {
	t.Parallel()
	p := newPlanLoop(t, "aider", captureResult{screen: planTestdata(t, "claude_plan_review_idle.txt")})
	p.output(t)
	_, desc := p.cc.GetCurrentStatus()
	assert.NotEqual(t, detection.PlanReviewContext, desc)
}
