package driver

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/queue"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tagging"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	waitDialog = " Do you want to proceed?\n ❯ 1. Yes\n   2. No\n\n Esc to cancel\n"
	waitRule   = "────────────────────────────────"
	waitIdle   = waitRule + "\n❯ \n" + waitRule + "\n  ? for shortcuts\n"
)

// composerPM is a pane whose screen the test sets; onSend says what a write turns it into.
type composerPM struct {
	proccontract.ProcessManager
	mu     sync.Mutex
	screen string
	sent   []string
	onSend func(keys string) string

	captureErr error
	dead       bool
}

func (p *composerPM) PaneExitStatus() (int, string, bool) { return 1, "", p.dead }

func (p *composerPM) HasLiveSessionNoCache() bool          { return !p.dead }
func (p *composerPM) HasSession() bool                     { return true }
func (p *composerPM) IsAlive() bool                        { return true }
func (p *composerPM) HasMeaningfulContent(string) bool     { return false }
func (p *composerPM) FilterBanners(c string) (string, int) { return c, 0 }
func (p *composerPM) HasUpdated() (bool, bool, string)     { return false, false, "" }
func (p *composerPM) CapturePaneContent() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.screen, p.captureErr
}
func (p *composerPM) SendKeys(keys string) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sent = append(p.sent, keys)
	if p.onSend != nil {
		p.screen = p.onSend(keys)
	}
	return len(keys), nil
}

func newComposerInstance(t *testing.T, pm *composerPM) (*instance.Instance, *queue.ReviewQueue) {
	t.Helper()
	inst := instance.NewWithData(fields.Data{Title: t.Name(), Program: "claude", Status: domain.Active, Tags: []string{tagging.TagBacklogWork}}).
		WithProcessManagerForTest(pm)
	inst.MarkStarted()
	inst.SetDialogGate(func() bool { return true })
	rq := queue.NewReviewQueue()
	inst.SetReviewQueue(rq)
	return inst, rq
}

func promptTick(inst *instance.Instance, sent *bool, state *promptState) {
	var at time.Time
	attempts := 0
	sendInitialPromptTick(context.Background(), inst, "do the thing", "", detection.StatusIdle,
		time.Now().Add(-time.Second), sent, &at, &attempts, state)
}

func TestInitialPrompt_should_AskForAttention_When_ADialogKeepsItBack(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	inst, rq := newComposerInstance(t, &composerPM{screen: waitDialog})
	var sent bool
	var state promptState

	promptTick(inst, &sent, &state)
	require.Empty(t, rq.List(), "not yet")
	state.wait.since = time.Now().Add(-dialogReportAfter)
	promptTick(inst, &sent, &state)

	require.Len(t, rq.List(), 1)
	assert.Contains(t, rq.List()[0].Context, "a dialog, approval or plan review is waiting")
	assert.False(t, sent)
}

func TestInitialPrompt_should_SayTheScreenIsUnreadable_When_NoDialogIsVisible(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	inst, rq := newComposerInstance(t, &composerPM{screen: "Segmentation fault\n"})
	var sent bool
	state := promptState{wait: dialogWait{since: time.Now().Add(-dialogReportAfter)}}

	promptTick(inst, &sent, &state)

	require.Len(t, rq.List(), 1)
	assert.Contains(t, rq.List()[0].Context, "could not be read or recognised")
	assert.NotContains(t, rq.List()[0].Context, "approval is waiting")
}

func TestInitialPrompt_should_LeaveTheTextUnsent_When_ADialogInterruptedIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pm := &composerPM{screen: waitIdle, onSend: func(string) string { return waitDialog }}
	inst, rq := newComposerInstance(t, pm)
	var sent bool
	var state promptState
	promptTick(inst, &sent, &state)
	require.Len(t, rq.List(), 1, "flagged at once")
	assert.Contains(t, rq.List()[0].Context, "waiting unsent")

	for _, screen := range []string{waitDialog, waitRule + "\n❯ do the thing\n" + waitRule + "\n", waitIdle} {
		pm.screen, pm.onSend = screen, nil
		promptTick(inst, &sent, &state)
	}

	assert.Equal(t, []string{"do the thing"}, pm.sent, "never retyped, Enter never pressed")
	assert.False(t, sent, "not recorded as delivered")
}

func TestInactivity_should_RestartAsBefore_When_ThePaneOnlyLooksUnfamiliar(t *testing.T) {
	t.Parallel()
	for name, pm := range map[string]*composerPM{
		"unrecognised layout": {screen: "Segmentation fault\n"},
		"capture error":       {captureErr: errors.New("no pane")},
		"dead pane":           {screen: waitDialog, dead: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst, _ := newComposerInstance(t, pm)
			inst.SetRetryProgress(func(st *domain.RetryState) { st.RetryMaxAttempts = 1 })
			now := time.Now()
			attempt := driverAttempt{startedAt: now.Add(-time.Hour), sentInitial: true}

			handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)

			assert.True(t, inst.IsRetryPending(), "the stall handling still runs")
		})
	}
}

func TestBacklogNudge_should_AskForAttentionAndNotRestart_When_ADialogKeepsItBack(t *testing.T) {
	t.Parallel()
	pm := &composerPM{screen: waitDialog}
	inst, rq := newComposerInstance(t, pm)
	var state promptState
	sentAt, _ := attemptBacklogNudge(context.Background(), inst, time.Hour, &state)
	require.True(t, sentAt.IsZero())
	state.wait.since = time.Now().Add(-dialogReportAfter)
	sentAt, _ = attemptBacklogNudge(context.Background(), inst, time.Hour, &state)
	require.True(t, sentAt.IsZero())
	assert.Len(t, rq.List(), 1)

	now := time.Now()
	attempt := driverAttempt{startedAt: now.Add(-time.Hour), sentInitial: true, nudgeSentAt: now.Add(-time.Hour)}
	cont, ret := handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)
	assert.False(t, cont)
	assert.False(t, ret)
	assert.False(t, inst.IsRetryPending(), "a session waiting on a person is not restarted")
	assert.Empty(t, pm.sent)
}

func TestBacklogNudge_should_NeitherRetypeNorRecordIt_When_EnterWasWithheld(t *testing.T) {
	t.Parallel()
	pm := &composerPM{screen: waitIdle, onSend: func(string) string { return waitDialog }}
	inst, rq := newComposerInstance(t, pm)
	now := time.Now()
	attempt := driverAttempt{startedAt: now.Add(-driverBacklogNudgeDelay - time.Second), sentInitial: true}

	handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)
	pm.screen, pm.onSend = waitIdle, nil
	handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)

	assert.Len(t, pm.sent, 1, "typed once, Enter never pressed")
	assert.True(t, attempt.nudgeSentAt.IsZero(), "not recorded as sent")
	require.Len(t, rq.List(), 1)
	assert.Contains(t, rq.List()[0].Context, "waiting unsent")
}

type oneApproval struct{}

func (oneApproval) GetApprovalMetadataBySession(string) []domain.ApprovalMetadata {
	return []domain.ApprovalMetadata{{CreatedAt: time.Now()}}
}

func TestSendAnswerKey_should_WriteNothing_When_AHookApprovalIsPending(t *testing.T) {
	t.Parallel()
	pm := &composerPM{screen: waitIdle}
	inst, _ := newComposerInstance(t, pm)
	mgr := statusmgr.NewInstanceStatusManager()
	mgr.SetApprovalProvider(oneApproval{})
	inst.SetStatusManager(mgr)

	assert.ErrorIs(t, sendAnswerKeyUnderLease(inst), writelease.ErrDialogPending)
	assert.Empty(t, pm.sent)
}
