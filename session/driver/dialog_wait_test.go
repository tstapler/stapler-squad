package driver

import (
	"context"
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
}

func (p *composerPM) HasSession() bool                     { return true }
func (p *composerPM) IsAlive() bool                        { return true }
func (p *composerPM) HasMeaningfulContent(string) bool     { return false }
func (p *composerPM) FilterBanners(c string) (string, int) { return c, 0 }
func (p *composerPM) HasUpdated() (bool, bool, string)     { return false, false, "" }
func (p *composerPM) CapturePaneContent() (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.screen, nil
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

	assert.Len(t, rq.List(), 1)
	assert.False(t, sent)
}

func TestInitialPrompt_should_PressEnterWithoutRetyping_When_ADialogInterruptedIt(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	pm := &composerPM{screen: waitIdle, onSend: func(string) string { return waitDialog }}
	inst, _ := newComposerInstance(t, pm)
	var sent bool
	var state promptState
	promptTick(inst, &sent, &state)
	promptTick(inst, &sent, &state)
	require.Equal(t, []string{"do the thing"}, pm.sent)

	pm.screen, pm.onSend = waitRule+"\n❯ do the thing\n"+waitRule+"\n", nil
	promptTick(inst, &sent, &state)

	assert.Equal(t, []string{"do the thing", "\r"}, pm.sent)
	assert.True(t, sent)
}

func TestBacklogNudge_should_AskForAttentionAndNotRestart_When_ADialogKeepsItBack(t *testing.T) {
	t.Parallel()
	pm := &composerPM{screen: waitDialog}
	inst, rq := newComposerInstance(t, pm)
	var state promptState
	require.True(t, attemptBacklogNudge(context.Background(), inst, time.Hour, &state).IsZero())
	state.wait.since = time.Now().Add(-dialogReportAfter)
	require.True(t, attemptBacklogNudge(context.Background(), inst, time.Hour, &state).IsZero())
	assert.Len(t, rq.List(), 1)

	now := time.Now()
	attempt := driverAttempt{startedAt: now.Add(-time.Hour), sentInitial: true, nudgeSentAt: now.Add(-time.Hour)}
	cont, ret := handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)
	assert.False(t, cont)
	assert.False(t, ret)
	assert.False(t, inst.IsRetryPending(), "a session waiting on a person is not restarted")
	assert.Empty(t, pm.sent)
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
