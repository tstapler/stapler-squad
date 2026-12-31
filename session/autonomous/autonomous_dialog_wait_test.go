package autonomous

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/writelease"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

const (
	dialogScreen = " Bash command\n\n Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n"
	ruleLine     = "────────────────────────────────"
	emptyScreen  = ruleLine + "\n❯ \n" + ruleLine + "\n  ? for shortcuts\n"
	reviewRow    = "● done        │   a plan step\n"
	reviewScreen = reviewRow + reviewRow + reviewRow + reviewRow + reviewRow +
		"              │   [ Start ]  enter to start · → to comment · esc to close\n" +
		ruleLine + "\n❯ \n" + ruleLine + "\n  ⏵⏵ auto mode on (shift+tab to cycle)\n"
	typedScreen = ruleLine + "\n❯ hello\n" + ruleLine + "\n  ? for shortcuts\n"
)

// screenPM is a fake pane whose visible screen the test controls.
type screenPM struct {
	fakeSendKeysProcessManager
	screenMu sync.Mutex
	screen   string
	onSend   func(keys string) (screen string)
}

func (s *screenPM) show(screen string) {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	s.screen = screen
}

func (s *screenPM) CapturePaneContent() (string, error) {
	s.screenMu.Lock()
	defer s.screenMu.Unlock()
	return s.screen, nil
}

func (s *screenPM) SendKeys(keys string) (int, error) {
	if s.onSend != nil {
		s.show(s.onSend(keys))
	}
	return s.fakeSendKeysProcessManager.SendKeys(keys)
}

func newDialogHarness(t *testing.T, pm *screenPM) (*stopHarness, *queue.ReviewQueue) {
	t.Helper()
	src := &fakeStopSource{status: detection.StatusIdle, tmuxAlive: true, ctrlActive: true}
	h := newStopHarness(t, &scriptedPool{steps: []poolStep{{resp: "NEXT_MESSAGE: hello"}}}, 1, src)
	h.inst.SetProcessManagerForTest(pm)
	h.inst.SetDialogGate(func() bool { return true })
	rq := queue.NewReviewQueue()
	h.inst.SetReviewQueue(rq)
	h.driver.dialogPoll, h.driver.dialogReportAfter = 5*time.Millisecond, 20*time.Millisecond
	return h, rq
}

func TestAutonomousDriver_should_WaitAndSurfaceIt_When_ADialogNeedsAPerson(t *testing.T) {
	t.Parallel()
	pm := &screenPM{screen: dialogScreen}
	h, rq := newDialogHarness(t, pm)
	h.startWithIdle(t)

	wait.RequireEventually(t, func() bool { return len(rq.List()) == 1 }, 5*time.Second, 5*time.Millisecond, "needs attention")
	assert.Empty(t, pm.recorded())
	assert.Empty(t, h.outcomes, "the run has not ended")

	pm.onSend = func(string) string { return typedScreen }
	pm.show(emptyScreen)
	assert.Equal(t, domain.StopReasonMaxTurns, h.outcome(t).StopReason)
	assert.Equal(t, []string{"hello", "\r"}, pm.recorded()[:2])
}

func TestAutonomousDriver_should_StopWithTheTextUnsent_When_ADialogInterruptsTheSubmit(t *testing.T) {
	t.Parallel()
	pm := &screenPM{screen: emptyScreen}
	pm.onSend = func(string) string { return dialogScreen }
	h, rq := newDialogHarness(t, pm)
	h.startWithIdle(t)

	assert.Equal(t, domain.StopReasonUnsentText, h.outcome(t).StopReason)
	assert.Equal(t, []string{"hello"}, pm.recorded(), "never retyped, Enter never pressed")
	require.Len(t, rq.List(), 1)
	assert.Contains(t, rq.List()[0].Context, "waiting unsent")
}

func TestAutonomousDriver_should_NotWait_When_NothingShowsAPersonIsNeeded(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]string{
		"unrecognised layout": "Segmentation fault\n",
		"numbered draft":      ruleLine + "\n❯ 1. fix the test\n  2. push\n" + ruleLine + "\n  custom status\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pm := &screenPM{screen: screen}
			h, _ := newDialogHarness(t, pm)
			h.startWithIdle(t)

			assert.NotEmpty(t, h.outcome(t).StopReason, "the run ends instead of waiting")
		})
	}
}

func TestAutonomousDriver_should_TypeNothing_When_ThePlanIsUnderReview(t *testing.T) {
	t.Parallel()
	for name, gate := range map[string]bool{"write gate on": true, "write gate off": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pm := &screenPM{screen: reviewScreen}
			h, rq := newDialogHarness(t, pm)
			h.inst.SetDialogGate(func() bool { return gate })
			h.startWithIdle(t)

			wait.RequireEventually(t, func() bool { return len(rq.List()) == 1 }, 5*time.Second, 5*time.Millisecond, "needs attention")
			assert.Empty(t, pm.recorded())

			pm.onSend = func(string) string { return typedScreen }
			pm.show(emptyScreen)
			assert.Equal(t, domain.StopReasonMaxTurns, h.outcome(t).StopReason)
		})
	}
}

// openingPool opens the plan pane while the driver waits for the orchestrator.
type openingPool struct {
	pm     *screenPM
	screen string
}

func (p *openingPool) CallBlocking(context.Context, headless.FeatureKey, string, string, headless.CallOptions, headless.CostSink) (string, error) {
	p.pm.show(p.screen)
	return "NEXT_MESSAGE: hello", nil
}

// The plan pane can open while the orchestrator call is in flight.
func TestAutonomousDriver_should_TypeNothing_When_ThePlanOpensDuringTheTurn(t *testing.T) {
	t.Parallel()
	pm := &screenPM{screen: emptyScreen}
	h, rq := newDialogHarness(t, pm)
	h.driver.headlessPool = &openingPool{pm: pm, screen: reviewScreen}
	h.startWithIdle(t)

	wait.RequireEventually(t, func() bool { return len(rq.List()) == 1 }, 5*time.Second, 5*time.Millisecond, "needs attention")
	assert.Empty(t, pm.recorded())
}

func TestNudgeStalledAutonomousSession_should_NotClaim_When_ADialogIsWaiting(t *testing.T) {
	t.Parallel()
	pm := &screenPM{screen: dialogScreen}
	inst := newNudgeWriterInstance(t, nudgeTestIdlePane, pm)
	inst.SetDialogGate(func() bool { return true })
	cc := &claimCounter{granted: true}

	err := nudgeStalledWith(context.Background(), inst, cc.claim, testNudgeSeams(inst))

	assert.ErrorIs(t, err, writelease.ErrDialogPending)
	assert.Zero(t, cc.calls.Load(), "a waiting dialog spends no nudge budget")
	assert.Empty(t, pm.recorded())
}
