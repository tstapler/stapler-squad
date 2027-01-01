package driver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tagging"
	"github.com/tstapler/stapler-squad/session/writelease"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// typedRecorder records everything typed into the pane.
type typedRecorder struct {
	stuckDialogProcessManager
	mu    sync.Mutex
	typed strings.Builder
}

func (r *typedRecorder) record(s string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.typed.WriteString(s)
}

func (r *typedRecorder) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.typed.String()
}

func (r *typedRecorder) SendKeys(keys string) (int, error) {
	r.record(keys)
	return len(keys), nil
}

func (r *typedRecorder) SendInputViaControlMode(_ context.Context, data []byte) error {
	r.record(string(data))
	return nil
}

func (r *typedRecorder) SendPromptWithEnter(p string) error {
	r.record(p)
	return nil
}

// The resumed pane shows the old conversation, and the prompt was "sent" in the old process:
// neither may suppress the continuation.
func TestStartSessionDriverWithContinuation_ShouldTypeThePrompt_WhenTheConversationAlreadyExists(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	t.Setenv("HOME", t.TempDir())
	shrinkDriverTiming(t)
	pm := &typedRecorder{stuckDialogProcessManager: stuckDialogProcessManager{dialogText: "⎿  $0.42\n> "}}
	inst := instance.NewWithData(fields.Data{
		Title: "cold-restore-continuation", Status: domain.Active, Tags: []string{tagging.TagBacklogWork},
	}).WithProcessManagerForTest(pm)
	inst.MarkStarted()
	inst.SetInitialPromptSentAt(time.Now().Add(-time.Hour))
	source := pisession.NewPiStatusSource(inst.Title, nil)
	source.SetStatusForTest(detection.StatusIdle)
	manager := statusmgr.NewInstanceStatusManager()
	manager.RegisterPiStatusSource(inst.Title, source)
	inst.SetStatusManager(manager)
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})

	StartSessionDriverWithContinuation(inst, "/tmp", "continue the interrupted work")

	wait.RequireEventually(t, func() bool { return strings.Contains(pm.text(), "continue the interrupted work") },
		10*time.Second, 10*time.Millisecond, "continuation prompt never typed")
	assert.True(t, inst.Driver().Running())
}

// withheldContinuation starts a continuation driver whose Enter is withheld. The conversation
// file already exists, and it returns that file and the count of submits.
func withheldContinuation(t *testing.T, unsentWait time.Duration) (*instance.Instance, *typedRecorder, string, *atomic.Int32) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	timing := shrinkDriverTiming(t)
	timing.unsentWait = unsentWait
	testDriverTiming.Store(&timing)
	submits := &atomic.Int32{}
	original := submitInitialPrompt
	submitInitialPrompt = func(_ context.Context, _ *instance.Instance, lease *writelease.HeldLease, _ string) error {
		lease.Release()
		submits.Add(1)
		return writelease.ErrEnterWithheld
	}
	t.Cleanup(func() { submitInitialPrompt = original })
	pm := &typedRecorder{stuckDialogProcessManager: stuckDialogProcessManager{
		dialogText: "remote: https://github.com/acme/app/pull/12\n> ",
	}}
	inst := instance.NewWithData(fields.Data{
		UUID: "withheld-uuid", Title: "cold-restore-withheld", Status: domain.Active, Tags: []string{tagging.TagBacklogWork},
		GitHubOwner: "acme", GitHubRepo: "app",
	}).WithProcessManagerForTest(pm).
		WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "withheld-conversation"})
	inst.MarkStarted()
	projects := filepath.Join(home, ".claude", "projects", "p")
	require.NoError(t, os.MkdirAll(projects, 0o755))
	conversation := filepath.Join(projects, "c.jsonl")
	require.NoError(t, os.WriteFile(conversation, []byte(userLine("withheld-conversation", "earlier turn", time.Now().Add(-time.Hour))), 0o600))
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})

	StartSessionDriverWithContinuation(inst, "/tmp", "continue")
	wait.RequireEventually(t, func() bool { return submits.Load() == 1 }, 10*time.Second, 10*time.Millisecond, "never submitted")
	return inst, pm, conversation, submits
}

func userLine(conversationID, content string, at time.Time) string {
	return fmt.Sprintf(`{"type":"user","sessionId":%q,"timestamp":%q,"message":{"role":"user","content":%s}}`+"\n",
		conversationID, at.UTC().Format(time.RFC3339Nano), content2JSON(content))
}

func content2JSON(content string) string {
	if strings.HasPrefix(content, "[") {
		return content
	}
	return fmt.Sprintf("%q", content)
}

// ticks waits for n more driver ticks.
func ticks(t *testing.T, pm *typedRecorder, n int32) {
	t.Helper()
	from := pm.contentCalls.Load()
	wait.RequireEventually(t, func() bool { return pm.contentCalls.Load() >= from+n }, 10*time.Second, 10*time.Millisecond, "driver stopped ticking")
}

// scanned reports whether the loop got past the initial-prompt phase, which gates the PR scan.
func scanned(inst *instance.Instance) bool { return inst.Snapshot().GitHub.GitHubPRNumber == 12 }

func assertNotRetypedNorRecorded(t *testing.T, inst *instance.Instance, pm *typedRecorder, submits *atomic.Int32) {
	t.Helper()
	assert.True(t, inst.GetInitialPromptSentAt().IsZero(), "withheld prompt recorded as sent")
	assert.Equal(t, int32(1), submits.Load(), "withheld prompt retyped")
	assert.Empty(t, pm.text(), "something was typed or Enter pressed")
}

// A held Enter leaves the text in the composer. The existing conversation must not count it sent.
func TestStartSessionDriverWithContinuation_ShouldKeepWaiting_WhenEnterIsWithheld(t *testing.T) {
	// Not t.Parallel(): swaps the package-wide submit func and driver timing.
	inst, pm, conversation, submits := withheldContinuation(t, 0)
	f, err := os.OpenFile(conversation, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(userLine("withheld-conversation", `[{"type":"tool_result","content":"ok"}]`, time.Now().Add(time.Second)))
	require.NoError(t, err)
	require.NoError(t, f.Close())
	ticks(t, pm, 5)

	assert.False(t, scanned(inst), "neither an old turn nor a tool result ends the wait")
	assertNotRetypedNorRecorded(t, inst, pm, submits)
}

func TestStartSessionDriverWithContinuation_ShouldResumeTheLoop_WhenAUserTurnFollows(t *testing.T) {
	// Not t.Parallel(): swaps the package-wide submit func and driver timing.
	inst, pm, conversation, submits := withheldContinuation(t, time.Hour)
	f, err := os.OpenFile(conversation, os.O_APPEND|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	_, err = f.WriteString(userLine("withheld-conversation", "go on", time.Now().Add(time.Second)))
	require.NoError(t, err)
	require.NoError(t, f.Close())

	wait.RequireEventually(t, func() bool { return scanned(inst) }, 10*time.Second, 10*time.Millisecond, "still waiting")
	assertNotRetypedNorRecorded(t, inst, pm, submits)
}

func TestStartSessionDriverWithContinuation_ShouldResumeTheLoop_AfterABoundedWait(t *testing.T) {
	// Not t.Parallel(): swaps the package-wide submit func and driver timing.
	inst, pm, _, submits := withheldContinuation(t, 200*time.Millisecond)

	wait.RequireEventually(t, func() bool { return scanned(inst) }, 10*time.Second, 10*time.Millisecond, "still waiting")
	ticks(t, pm, 3)
	assertNotRetypedNorRecorded(t, inst, pm, submits)
}

func TestSettleUnsentContinuation_ShouldHoldTheNudge_OnlyWhenNobodySubmitted(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "settle"})
	now := time.Now()
	attempt := driverAttempt{prompt: promptState{unsent: true, intoExistingConversation: true, withheldAt: now.Add(-time.Hour)}}

	attempt.settleUnsentContinuation(context.Background(), inst, time.Minute, now)

	assert.True(t, attempt.sentInitial)
	assert.Equal(t, now, attempt.startedAt, "inactivity starts afresh")
	assert.True(t, attempt.nudge.unsent, "a nudge would submit the text left in the composer")
}

// continuationWithUserTurn writes a conversation holding one turn of the given shape, made after
// the relaunch, and runs a continuation driver over it until the loop passes the send phase.
func continuationWithUserTurn(t *testing.T, extra string) (*instance.Instance, *typedRecorder) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	shrinkDriverTiming(t)
	pm := &typedRecorder{stuckDialogProcessManager: stuckDialogProcessManager{
		dialogText: "remote: https://github.com/acme/app/pull/12\n> ",
	}}
	inst := instance.NewWithData(fields.Data{
		UUID: "turn-uuid", Title: "cold-restore-user-turn", Status: domain.Active, Tags: []string{tagging.TagBacklogWork},
		GitHubOwner: "acme", GitHubRepo: "app",
	}).WithProcessManagerForTest(pm).
		WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "turn-conversation"})
	inst.MarkStarted()
	inst.MarkRelaunchedForTest()
	source := pisession.NewPiStatusSource(inst.Title, nil)
	source.SetStatusForTest(detection.StatusIdle)
	manager := statusmgr.NewInstanceStatusManager()
	manager.RegisterPiStatusSource(inst.Title, source)
	inst.SetStatusManager(manager)
	projects := filepath.Join(home, ".claude", "projects", "p")
	require.NoError(t, os.MkdirAll(projects, 0o755))
	// The turn lands before the driver starts, and many replies follow it.
	at := time.Now()
	body := userLine("turn-conversation", "go on", at)
	if extra != "" {
		body = strings.Replace(body, `{"type"`, `{`+extra+`,"type"`, 1)
	}
	body += strings.Repeat(userLine("turn-conversation", `[{"type":"tool_result","content":"ok"}]`, at.Add(time.Second)), 1500)
	require.NoError(t, os.WriteFile(filepath.Join(projects, "c.jsonl"), []byte(body), 0o600))
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})

	StartSessionDriverWithContinuation(inst, "/tmp", "continue the interrupted work")
	return inst, pm
}

func TestStartSessionDriverWithContinuation_ShouldTypeNothing_WhenAUserTurnFollowedTheRelaunch(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	inst, pm := continuationWithUserTurn(t, "")

	wait.RequireEventually(t, func() bool { return scanned(inst) }, 10*time.Second, 10*time.Millisecond, "never left the send phase")
	assert.Empty(t, pm.text(), "continuation injected over the user's turn")
	assert.True(t, inst.GetInitialPromptSentAt().IsZero())
}

// Claude Code writes its own "user" records on resume; they are not somebody's turn.
func TestStartSessionDriverWithContinuation_ShouldTypeThePrompt_WhenOnlyAMetaRecordFollowedTheRelaunch(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	_, pm := continuationWithUserTurn(t, `"isMeta":true`)

	wait.RequireEventually(t, func() bool { return strings.Contains(pm.text(), "continue the interrupted work") },
		10*time.Second, 10*time.Millisecond, "continuation prompt never typed")
}

// A finished background task writes a "user" record that only its origin marks.
func TestStartSessionDriverWithContinuation_ShouldTypeThePrompt_WhenOnlyATaskNotificationFollowedTheRelaunch(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	_, pm := continuationWithUserTurn(t, `"origin":{"kind":"task-notification"}`)

	wait.RequireEventually(t, func() bool { return strings.Contains(pm.text(), "continue the interrupted work") },
		10*time.Second, 10*time.Millisecond, "continuation prompt never typed")
}

func TestStartSessionDriverWithContinuation_ShouldTypeNothing_WhenAHumanOriginTurnFollowedTheRelaunch(t *testing.T) {
	// Not t.Parallel(): isolates HOME and shrinks the package-wide driver timing.
	inst, pm := continuationWithUserTurn(t, `"origin":{"kind":"human"}`)

	wait.RequireEventually(t, func() bool { return scanned(inst) }, 10*time.Second, 10*time.Millisecond, "never left the send phase")
	assert.Empty(t, pm.text())
}

// The wait expires first and the person submits the held text later: the reminder nudge, not a
// restart, must follow.
func TestHandleInactivityTick_ShouldNudgeAgain_WhenAHeldContinuationIsSubmittedAfterTheWait(t *testing.T) {
	// Not t.Parallel(): isolates HOME.
	home := t.TempDir()
	t.Setenv("HOME", home)
	projects := filepath.Join(home, ".claude", "projects", "p")
	require.NoError(t, os.MkdirAll(projects, 0o755))
	conversation := filepath.Join(projects, "c.jsonl")
	now := time.Now()
	require.NoError(t, os.WriteFile(conversation, []byte(userLine("late-conversation", "earlier turn", now.Add(-2*time.Hour))), 0o600))
	pm := &composerPM{screen: waitIdle}
	inst, _ := newComposerInstance(t, pm)
	inst.WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "late-conversation"})
	attempt := driverAttempt{prompt: promptState{unsent: true, intoExistingConversation: true, withheldAt: now.Add(-time.Hour)}}
	attempt.settleUnsentContinuation(context.Background(), inst, time.Minute, now)
	later := now.Add(driverBacklogNudgeDelay + time.Second)
	handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, now)
	require.True(t, attempt.nudge.unsent, "nobody has submitted the held text yet")

	require.NoError(t, os.WriteFile(conversation, []byte(userLine("late-conversation", "go on", now)), 0o600))
	handleInactivityTick(context.Background(), inst, "", retryEverything(), nil, &attempt, later)

	assert.False(t, attempt.nudge.unsent)
	assert.Equal(t, 1, strings.Count(strings.Join(pm.sent, ""), "/backlog/status"), "the reminder nudge")
	assert.False(t, inst.IsRetryPending())
}

func TestContinuationSkippedSend_ShouldStillRetryAnEarlyCrash(t *testing.T) {
	// Not t.Parallel(): isolates HOME.
	home := t.TempDir()
	t.Setenv("HOME", home)
	projects := filepath.Join(home, ".claude", "projects", "p")
	require.NoError(t, os.MkdirAll(projects, 0o755))
	now := time.Now()
	require.NoError(t, os.WriteFile(filepath.Join(projects, "c.jsonl"),
		[]byte(userLine("crash-conversation", "go on", now)), 0o600))
	skips := map[string]func(*driverAttempt, *instance.Instance){
		"superseded": func(a *driverAttempt, inst *instance.Instance) {
			a.prompt.relaunchedAt = now.Add(-time.Minute)
			require.True(t, a.continuationSuperseded(context.Background(), inst, now))
		},
		"withheld": func(a *driverAttempt, inst *instance.Instance) {
			a.prompt.unsent, a.prompt.withheldAt = true, now.Add(-time.Hour)
			a.settleUnsentContinuation(context.Background(), inst, time.Minute, now)
		},
	}
	for name, skip := range skips {
		t.Run(name, func(t *testing.T) {
			inst, _ := newComposerInstance(t, &composerPM{screen: waitIdle})
			inst.WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "crash-conversation"})
			inst.RetryMaxAttempts = retryEverything().MaxAttempts // driver start snapshots this
			attempt := driverAttempt{prompt: promptState{intoExistingConversation: true}}
			skip(&attempt, inst)

			handleStoppedStatus(context.Background(), inst, domain.Stopped, "", "continue", retryEverything(), nil,
				attempt.sentInitial, attempt.initialPromptSentAt)

			assert.True(t, inst.IsRetryPending(), "an early crash was treated as completion")
			assert.True(t, inst.GetInitialPromptSentAt().IsZero(), "persisted as sent")
		})
	}
}
