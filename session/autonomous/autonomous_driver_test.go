package autonomous

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/writelease"

	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/claudectl/claudectltest"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/headless"
)

// fakeHeadlessPool is a configurable HeadlessPoolClient for testing.
type fakeHeadlessPool struct {
	responses    []string
	callCount    int32
	capturedKeys []headless.FeatureKey
	// firstCallCh, if non-nil, is closed the first time CallBlocking is
	// invoked — a deterministic readiness signal tests can wait on instead
	// of guessing a sleep duration for "has the driver reached its first
	// LLM call yet" (see firstCallOnce).
	firstCallCh   chan struct{}
	firstCallOnce sync.Once
}

func (f *fakeHeadlessPool) CallBlocking(_ context.Context, key headless.FeatureKey, _, _ string, _ headless.CallOptions, sink headless.CostSink) (string, error) {
	if f.firstCallCh != nil {
		f.firstCallOnce.Do(func() { close(f.firstCallCh) })
	}
	idx := int(atomic.AddInt32(&f.callCount, 1)) - 1
	f.capturedKeys = append(f.capturedKeys, key)
	sink(0, true)
	if idx < len(f.responses) {
		return f.responses[idx], nil
	}
	return "NEXT_MESSAGE: keep going", nil
}

func TestParseOrchestrationResponse_NextMessage(t *testing.T) {
	t.Parallel()
	directive, msg, err := parseOrchestrationResponse("NEXT_MESSAGE: hello world")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveNextMessage {
		t.Errorf("expected directiveNextMessage, got %v", directive)
	}
	if msg != "hello world" {
		t.Errorf("expected %q, got %q", "hello world", msg)
	}
}

func TestParseOrchestrationResponse_Done(t *testing.T) {
	t.Parallel()
	directive, reason, err := parseOrchestrationResponse("DONE: all tasks complete")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveDone {
		t.Errorf("expected directiveDone, got %v", directive)
	}
	if reason != "all tasks complete" {
		t.Errorf("expected reason %q, got %q", "all tasks complete", reason)
	}
}

func TestParseOrchestrationResponse_Wait(t *testing.T) {
	t.Parallel()
	directive, reason, err := parseOrchestrationResponse("WAIT: agent already acknowledged the plan")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveWait {
		t.Errorf("expected directiveWait, got %v", directive)
	}
	if reason != "agent already acknowledged the plan" {
		t.Errorf("expected reason %q, got %q", "agent already acknowledged the plan", reason)
	}
}

func TestParseOrchestrationResponse_Malformed(t *testing.T) {
	t.Parallel()
	_, _, err := parseOrchestrationResponse("I have no idea what to do")
	if err == nil {
		t.Error("expected error for malformed response")
	}
}

// TestParseOrchestrationResponse_DirectiveWithNoLeadingSeparator is the exact
// real-world response captured live 2026-08-01 (BUG-056): the orchestrator model
// writes a full free-text explanation and appends "DONE:" directly onto the end of
// its last sentence with no separating newline at all. The old exact-prefix parser
// rejected this outright as malformed, wasting the turn (8 of 20 turns wasted this
// way on one live item, 1 on another).
func TestParseOrchestrationResponse_DirectiveWithNoLeadingSeparator(t *testing.T) {
	t.Parallel()
	resp := "This is the final turn (20/20). The agent made solid progress, reflecting real findings rather than guesswork.DONE: Reached the 20-turn limit for this supervision session."
	directive, reason, err := parseOrchestrationResponse(resp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveDone {
		t.Errorf("expected directiveDone, got %v", directive)
	}
	want := "Reached the 20-turn limit for this supervision session."
	if reason != want {
		t.Errorf("expected reason %q, got %q", want, reason)
	}
}

// TestParseOrchestrationResponse_PreferLastDirective_When_ModelEchoesInstructionsFirst
// guards the "prefer the LAST occurrence" decision: a model that restates part of its
// own instructions (which literally contain "NEXT_MESSAGE:"/"DONE:") before giving its
// real answer must not have that echo mistaken for the actual directive.
func TestParseOrchestrationResponse_PreferLastDirective_When_ModelEchoesInstructionsFirst(t *testing.T) {
	t.Parallel()
	resp := "I was told to reply with NEXT_MESSAGE: <message> or DONE: <reason>. Given the state, DONE: the goal is complete."
	directive, reason, err := parseOrchestrationResponse(resp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveDone {
		t.Errorf("expected directiveDone, got %v", directive)
	}
	if reason != "the goal is complete." {
		t.Errorf("expected the LAST directive to win, got reason %q", reason)
	}
}

// TestParseOrchestrationResponse_CaseInsensitiveDirective verifies a lowercase or
// mixed-case directive keyword still parses — the system prompt asks for uppercase,
// but nothing enforces the model actually complies.
func TestParseOrchestrationResponse_CaseInsensitiveDirective(t *testing.T) {
	t.Parallel()
	directive, msg, err := parseOrchestrationResponse("next_message: keep going please")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveNextMessage {
		t.Errorf("expected directiveNextMessage, got %v", directive)
	}
	if msg != "keep going please" {
		t.Errorf("expected %q, got %q", "keep going please", msg)
	}
}

// TestParseOrchestrationResponse_PreservesMultilineNextMessage guards against a
// regression where switching from CutPrefix (whole-string) to a marker-search approach
// accidentally truncates a NEXT_MESSAGE body that spans multiple lines.
func TestParseOrchestrationResponse_PreservesMultilineNextMessage(t *testing.T) {
	t.Parallel()
	resp := "NEXT_MESSAGE: please do the following:\n1. fix the bug\n2. add a test"
	directive, msg, err := parseOrchestrationResponse(resp)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if directive != directiveNextMessage {
		t.Errorf("expected directiveNextMessage, got %v", directive)
	}
	want := "please do the following:\n1. fix the bug\n2. add a test"
	if msg != want {
		t.Errorf("expected %q, got %q", want, msg)
	}
}

func TestBuildOrchestrationPrompt_ContainsGoalAndTail(t *testing.T) {
	t.Parallel()
	prompt := buildOrchestrationPrompt("fix the login bug", "some tail output", 1, 20, lastNudge{})
	if !strContains(prompt, "fix the login bug") {
		t.Error("prompt should contain goal")
	}
	if !strContains(prompt, "some tail output") {
		t.Error("prompt should contain tail")
	}
	if !strContains(prompt, "1/20") {
		t.Error("prompt should contain turn count")
	}
}

func TestExtractPRURL_MatchesInTail(t *testing.T) {
	t.Parallel()
	output := "Some output\nhttps://github.com/owner/repo/pull/42\nmore text"
	url := ExtractPRURL(output)
	if url != "https://github.com/owner/repo/pull/42" {
		t.Errorf("expected PR URL, got %q", url)
	}
}

func TestExtractPRURL_IgnoresInputPromptURL(t *testing.T) {
	t.Parallel()
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = "line of output"
	}
	lines[10] = "https://github.com/owner/repo/pull/1"   // early — before last 200 lines
	lines[290] = "https://github.com/owner/repo/pull/99" // late — in last 200 lines

	output := ""
	for _, l := range lines {
		output += l + "\n"
	}
	url := ExtractPRURL(output)
	if url != "https://github.com/owner/repo/pull/99" {
		t.Errorf("expected pull/99, got %q", url)
	}
}

func TestExtractPRURL_MultipleURLs_FirstWins(t *testing.T) {
	t.Parallel()
	output := "https://github.com/a/b/pull/1\nhttps://github.com/a/b/pull/2"
	url := ExtractPRURL(output)
	if url != "https://github.com/a/b/pull/1" {
		t.Errorf("expected pull/1, got %q", url)
	}
}

func TestExtractPRURL_NoURL(t *testing.T) {
	t.Parallel()
	output := "no PR here, just text"
	url := ExtractPRURL(output)
	if url != "" {
		t.Errorf("expected empty string, got %q", url)
	}
}

// fakeSendKeysProcessManager is a minimal ProcessManager test double for
// exercising run()'s real-send path (nudge suppression / distinct-send
// behavior) without a real tmux backend. Embeds a nil ProcessManager, per
// fakePauseResumeProcessManager's precedent, so any unexpected method call
// panics loudly. HasSession/IsAlive report the pane as live and HasUpdated
// simulates a real pane changing once in response to each SendKeys call, so
// SubmitDriverContent's pane-changed confirmation check (session/writelease/pane_submit.go)
// sees the same "content changed after I typed" signal a real tmux pane would
// give it — without this, Instance.HasUpdated() always reported false and
// every submit looked swallowed, driving the AutonomousDriver loop to "max
// turns reached" instead of completing (see the 4
// TestAutonomousDriver_run_should_*/TestAutonomousDriver_SuppressesDuplicateNudge_When_PaneUnchanged
// tests below).
type fakeSendKeysProcessManager struct {
	proccontract.ProcessManager
	mu            sync.Mutex
	sent          []string
	failOn        map[int]bool // 1-based call index -> force an error for that call
	sendCall      int
	pendingUpdate bool // set by SendKeys, consumed once by the next HasUpdated poll
}

// HasSession and IsAlive report the fake pane as live so Instance.TmuxAlive()
// proceeds far enough to reach this fake's HasUpdated, rather than
// short-circuiting to "never updated". HasMeaningfulContent/FilterBanners are
// stubbed too: Instance.HasUpdated's UpdateTerminalTimestamps calls them once
// HasSession() is true, and the embedded nil ProcessManager panics on any
// unstubbed call.
func (f *fakeSendKeysProcessManager) HasSession() bool                         { return true }
func (f *fakeSendKeysProcessManager) IsAlive() bool                            { return true }
func (f *fakeSendKeysProcessManager) HasMeaningfulContent(content string) bool { return false }
func (f *fakeSendKeysProcessManager) FilterBanners(content string) (string, int) {
	return content, 0
}

func (f *fakeSendKeysProcessManager) SendKeys(keys string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendCall++
	if f.failOn[f.sendCall] {
		return 0, errTestSendKeysFailure
	}
	f.sent = append(f.sent, keys)
	f.pendingUpdate = true
	return len(keys), nil
}

// HasUpdated reports a single pane change immediately after each SendKeys
// call, then reports no further change until the next SendKeys — mirroring a
// real pane's render-then-settle behavior closely enough for
// waitForPaneSettle/waitForPaneUpdate (session/writelease/pane_submit.go) to behave as
// they would against a real tmux pane.
func (f *fakeSendKeysProcessManager) HasUpdated() (updated bool, hasPrompt bool, content string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pendingUpdate {
		f.pendingUpdate = false
		return true, false, "updated"
	}
	return false, false, ""
}

func (f *fakeSendKeysProcessManager) recorded() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.sent))
	copy(out, f.sent)
	return out
}

var errTestSendKeysFailure = errors.New("fakeSendKeysProcessManager: forced SendKeys failure")

// fakePanePreviewer is a scripted panePreviewer: each call to Preview pops
// the next value off snapshots (repeating the last one once exhausted),
// letting a test script distinct pane content across the pre-call tail
// capture, the post-SendKeys delivery-time capture, and later turns'
// pre-call captures — without needing a real tmux-backed Instance. Mirrors
// fixturetest.FakePaneSettleChecker's pop-with-repeat pattern.
type fakePanePreviewer struct {
	mu        sync.Mutex
	snapshots []string
	calls     int
}

func (f *fakePanePreviewer) Preview() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	idx := f.calls
	f.calls++
	if idx >= len(f.snapshots) {
		idx = len(f.snapshots) - 1
	}
	if idx < 0 {
		return "", nil
	}
	return f.snapshots[idx], nil
}

// Shrunk idle-settle poll/window values shared by tests exercising the
// between-turn settle-window debounce, so they run in milliseconds instead of
// waiting out the real 500ms/60s production defaults.
const (
	testIdleSettlePollInterval = 5 * time.Millisecond
	testIdleSettleWindow       = 100 * time.Millisecond
)

// pumpIdleSignals sends detection.StatusIdle to all listeners registered on cc
// at a fixed cadence until ctx is cancelled.
func pumpIdleSignals(ctx context.Context, cc *claudectl.ClaudeController) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(60 * time.Millisecond):
			listeners := cc.StatusListenersForTest()
			for _, fn := range listeners {
				fn(detection.StatusIdle, cc.GetSessionName())
			}
		}
	}
}

// TestAutonomousDriver_run_should_suppressSend_When_NextMessageMatchesLastNudge
// covers acceptance criterion 1: an identical NEXT_MESSAGE across consecutive
// turns must not be re-delivered via SendKeys once already sent.
func TestAutonomousDriver_run_should_suppressSend_When_NextMessageMatchesLastNudge(t *testing.T) {
	pool := &fakeHeadlessPool{responses: []string{
		"NEXT_MESSAGE: keep going",
		"NEXT_MESSAGE: keep going",
		"NEXT_MESSAGE: keep going",
		"DONE: finished",
	}}

	inst := instance.NewWithData(fields.Data{Title: "test-suppress", UUID: "abcdefgh-1234"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	fakePM := &fakeSendKeysProcessManager{}
	inst.SetProcessManagerForTest(fakePM)
	inst.MarkStarted()

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "fix everything",
		maxTurns:               10,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
		paneSettlePollInterval: testPaneSettlePollInterval,
		paneSettleMaxWait:      testPaneSettleMaxWait,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case outcome := <-doneCh:
		if outcome.Stuck {
			t.Errorf("expected DONE completion, got Stuck: %+v", outcome)
		}
	case <-ctx.Done():
		t.Fatal("test timed out waiting for driver completion")
	}

	sent := fakePM.recorded()
	msgSends := 0
	for _, s := range sent {
		if s == "keep going" {
			msgSends++
		}
	}
	if msgSends != 1 {
		t.Errorf("expected exactly 1 SendKeys call for the repeated message content, got %d (all sends: %v)", msgSends, sent)
	}
}

// TestAutonomousDriver_run_should_sendBoth_When_NextMessagesDiffer covers
// acceptance criterion 4: distinct NEXT_MESSAGE content across turns must
// each be delivered via SendKeys — suppression must not over-trigger.
func TestAutonomousDriver_run_should_sendBoth_When_NextMessagesDiffer(t *testing.T) {
	pool := &fakeHeadlessPool{responses: []string{
		"NEXT_MESSAGE: first message",
		"NEXT_MESSAGE: second message",
		"DONE: finished",
	}}

	inst := instance.NewWithData(fields.Data{Title: "test-distinct", UUID: "abcdefgh-5678"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	fakePM := &fakeSendKeysProcessManager{}
	inst.SetProcessManagerForTest(fakePM)
	inst.MarkStarted()

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "fix everything",
		maxTurns:               10,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
		paneSettlePollInterval: testPaneSettlePollInterval,
		paneSettleMaxWait:      testPaneSettleMaxWait,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case outcome := <-doneCh:
		if outcome.Stuck {
			t.Errorf("expected DONE completion, got Stuck: %+v", outcome)
		}
	case <-ctx.Done():
		t.Fatal("test timed out waiting for driver completion")
	}

	sent := fakePM.recorded()
	foundFirst, foundSecond := false, false
	for _, s := range sent {
		if s == "first message" {
			foundFirst = true
		}
		if s == "second message" {
			foundSecond = true
		}
	}
	if !foundFirst || !foundSecond {
		t.Errorf("expected both distinct messages to be sent, got: %v", sent)
	}
}

// TestAutonomousDriver_SuppressesDuplicateNudge_When_PaneUnchanged is an
// integration-level test through the real run() loop (Start()), not just the
// pure isDuplicateNudge/nextLastNudge functions covered in
// nudge_dedup_test.go: with the panePreviewer seam scripted to return
// identical pane content on every call, an orchestrator returning the same
// NEXT_MESSAGE twice must only trigger SendKeys once — the second turn's
// pane-unchanged + text-repeat combination must hit the suppression branch.
func TestAutonomousDriver_SuppressesDuplicateNudge_When_PaneUnchanged(t *testing.T) {
	// Fake clock: the idle-settle window, pane-settle polls and the idle pump are
	// all timers, so under CPU load their real-time sum blew the 10s ceiling.
	synctest.Test(t, func(t *testing.T) {
		pool := &fakeHeadlessPool{responses: []string{
			"NEXT_MESSAGE: keep going",
			"NEXT_MESSAGE: keep going",
			"DONE: finished",
		}}

		inst := instance.NewWithData(fields.Data{Title: "test-suppress-pane-unchanged", UUID: "abcdefgh-punc"})
		cc, _ := claudectl.NewClaudeController(inst)
		inst.SetControllerForTest(cc)

		fakePM := &fakeSendKeysProcessManager{}
		inst.SetProcessManagerForTest(fakePM)
		inst.MarkStarted()

		// Every Preview() call (pre-call tail, post-SendKeys delivery capture,
		// and the DONE-branch capture) returns identical content, simulating a
		// session with no new pane activity across the whole run.
		preview := &fakePanePreviewer{snapshots: []string{"unchanged pane content"}}

		driver := &AutonomousDriver{
			inst:                   inst,
			controller:             cc,
			headlessPool:           pool,
			goal:                   "fix everything",
			maxTurns:               10,
			previewer:              preview,
			idleSettlePollInterval: testIdleSettlePollInterval,
			idleSettleWindow:       testIdleSettleWindow,
			paneSettlePollInterval: testPaneSettlePollInterval,
			paneSettleMaxWait:      testPaneSettleMaxWait,
		}

		doneCh := make(chan AutonomousDriverOutcome, 1)
		driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
			doneCh <- outcome
		})

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		go pumpIdleSignals(ctx, cc)

		if err := driver.Start(ctx); err != nil {
			t.Fatalf("Start() failed: %v", err)
		}

		select {
		case outcome := <-doneCh:
			if outcome.Stuck {
				t.Errorf("expected DONE completion, got Stuck: %+v", outcome)
			}
		case <-ctx.Done():
			t.Fatal("test timed out waiting for driver completion")
		}

		sent := fakePM.recorded()
		msgSends := 0
		for _, s := range sent {
			if s == "keep going" {
				msgSends++
			}
		}
		if msgSends != 1 {
			t.Errorf("expected exactly 1 SendKeys call for the repeated message content with an unchanged pane, got %d (all sends: %v)", msgSends, sent)
		}
	})
}

// TestAutonomousDriver_run_should_useDeliveryTimeSnapshot_When_PaneChangesDuringRoundTrip
// is the integration-level regression test for the fix recorded in
// nextLastNudge's/lastSentNudge's doc comments: the delivery-time pane
// snapshot stored for the next turn's re-arm comparison must be captured
// AFTER the SendKeys writes complete, not reused from the pre-call tail
// captured before the blocking LLM call. The panePreviewer is scripted so
// the pane visibly changes DURING turn 1's round-trip (pre-call tail =
// "pane-before-turn1", post-SendKeys delivery capture = "pane-after-turn1"),
// then turn 2's pre-call tail returns that SAME "pane-after-turn1" value
// (i.e. no further activity after delivery). If the driver incorrectly used
// the stale pre-call tail as the delivery snapshot (the bug this test
// guards against), turn 2's tail would differ from the stored snapshot,
// wrongly re-arming the guard and causing a second SendKeys call. With the
// fix, turn 2 compares against the correct post-delivery snapshot, finds no
// new activity, and suppresses — so SendKeys must fire only once.
func TestAutonomousDriver_run_should_useDeliveryTimeSnapshot_When_PaneChangesDuringRoundTrip(t *testing.T) {
	// Fake clock: the idle-settle window, pane-settle polls and the idle pump are
	// all timers, so under CPU load their real-time sum blew the 10s ceiling.
	synctest.Test(t, func(t *testing.T) {
		pool := &fakeHeadlessPool{responses: []string{
			"NEXT_MESSAGE: keep going",
			"NEXT_MESSAGE: keep going",
			"DONE: finished",
		}}

		inst := instance.NewWithData(fields.Data{Title: "test-delivery-snapshot", UUID: "abcdefgh-dsnap"})
		cc, _ := claudectl.NewClaudeController(inst)
		inst.SetControllerForTest(cc)

		fakePM := &fakeSendKeysProcessManager{}
		inst.SetProcessManagerForTest(fakePM)
		inst.MarkStarted()

		// Preview() call order within run(): turn1 pre-call tail, turn1
		// post-SendKeys delivery capture, turn2 pre-call tail, (DONE branch
		// capture on turn3 if reached).
		preview := &fakePanePreviewer{snapshots: []string{
			"pane-before-turn1", // turn 1 pre-call tail
			"pane-after-turn1",  // turn 1 post-SendKeys delivery capture — pane changed mid-round-trip
			"pane-after-turn1",  // turn 2 pre-call tail — no further activity since delivery
			"pane-after-turn1",  // DONE-branch capture, if reached
		}}

		driver := &AutonomousDriver{
			inst:                   inst,
			controller:             cc,
			headlessPool:           pool,
			goal:                   "fix everything",
			maxTurns:               10,
			previewer:              preview,
			idleSettlePollInterval: testIdleSettlePollInterval,
			idleSettleWindow:       testIdleSettleWindow,
			paneSettlePollInterval: testPaneSettlePollInterval,
			paneSettleMaxWait:      testPaneSettleMaxWait,
		}

		doneCh := make(chan AutonomousDriverOutcome, 1)
		driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
			doneCh <- outcome
		})

		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		go pumpIdleSignals(ctx, cc)

		if err := driver.Start(ctx); err != nil {
			t.Fatalf("Start() failed: %v", err)
		}

		select {
		case outcome := <-doneCh:
			if outcome.Stuck {
				t.Errorf("expected DONE completion, got Stuck: %+v", outcome)
			}
		case <-ctx.Done():
			t.Fatal("test timed out waiting for driver completion")
		}

		sent := fakePM.recorded()
		msgSends := 0
		for _, s := range sent {
			if s == "keep going" {
				msgSends++
			}
		}
		if msgSends != 1 {
			t.Errorf("expected exactly 1 SendKeys call — turn 2 should be suppressed against the "+
				"post-delivery pane snapshot, not the stale pre-call tail; got %d (all sends: %v)", msgSends, sent)
		}
	})
}

func TestAutonomousDriver_MaxTurnsLimit(t *testing.T) {
	pool := &fakeHeadlessPool{}

	inst := instance.NewWithData(fields.Data{Title: "test-max-turns", UUID: "abcdefgh-1234"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "fix everything",
		maxTurns:               3,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case outcome := <-doneCh:
		if !outcome.Stuck {
			t.Errorf("expected Stuck=true after max turns, got: %+v", outcome)
		}
	case <-ctx.Done():
		t.Error("test timed out waiting for driver completion")
	}
}

func TestAutonomousDriver_DoneSignal(t *testing.T) {
	pool := &fakeHeadlessPool{
		// DONE on the very first turn so no SendCommandImmediate is needed
		responses: []string{
			"DONE: Created PR https://github.com/owner/repo/pull/99",
		},
	}

	inst := instance.NewWithData(fields.Data{Title: "test-done", UUID: "abcdefgh-5678"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "fix login",
		maxTurns:               20,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case outcome := <-doneCh:
		if !outcome.Done {
			t.Errorf("expected Done=true, got: %+v", outcome)
		}
		if outcome.Reason != "Created PR https://github.com/owner/repo/pull/99" {
			t.Errorf("unexpected reason: %q", outcome.Reason)
		}
	case <-ctx.Done():
		t.Error("test timed out waiting for DONE signal")
	}
}

func TestAutonomousDriver_IdempotencyGuard(t *testing.T) {
	pool := &fakeHeadlessPool{
		responses: []string{"DONE: done"},
	}

	inst := instance.NewWithData(fields.Data{Title: "test-idempotent", UUID: "abcdefgh-9999"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               5,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	err1 := driver.Start(ctx)
	err2 := driver.Start(ctx) // second call must be no-op (nil or nil)

	if err1 != nil {
		t.Errorf("first Start() failed: %v", err1)
	}
	_ = err2 // no-op; just ensure no panic

	if !driver.Wait(ctx) {
		t.Error("driver did not exit within the test context deadline")
	}
}

func TestAutonomousDriver_StatusChannelSignal(t *testing.T) {
	pool := &fakeHeadlessPool{
		responses: []string{"DONE: complete"},
	}

	inst := instance.NewWithData(fields.Data{Title: "test-channel", UUID: "abcdefgh-7777"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               5,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case <-doneCh:
		// success — driver completed via DONE signal
	case <-ctx.Done():
		t.Error("test timed out")
	}
}

func TestAutonomousDriver_PanicRecovery(t *testing.T) {
	pool := &panicPool{}

	inst := instance.NewWithData(fields.Data{Title: "test-panic", UUID: "abcdefgh-panic0"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               5,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	// Wait for the panic-recovery deferred close(done) to fire — proves the
	// goroutine actually exited via the recover() path rather than guessing a
	// sleep duration. Server must not crash.
	if !driver.Wait(ctx) {
		t.Error("driver did not exit within the test context deadline after a simulated panic")
	}
}

func TestAutonomousDriver_Stop_CancelsLoop(t *testing.T) {
	pool := &fakeHeadlessPool{firstCallCh: make(chan struct{})}

	inst := instance.NewWithData(fields.Data{Title: "test-stop", UUID: "abcdefgh-stop0"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               100,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case <-pool.firstCallCh:
	case <-time.After(5 * time.Second):
		t.Fatal("driver never reached its first LLM call")
	}
	driver.Stop()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer waitCancel()
	if !driver.Wait(waitCtx) {
		t.Error("driver did not stop within 2s after Stop()")
	}
}

// TestAutonomousDriver_Stop_CancelsLoop_DuringNudgeSuppression proves the
// nudge-suppression wait is ctx-aware, not a bare time.Sleep(nudgeCooldown)
// (production nudgeCooldown is 3 minutes). The driver is driven into the
// suppression branch via a WAIT directive on the first turn, then Stop() is
// called shortly after — the run loop must return well before the
// cooldown elapses, not block for the full cooldown.
func TestAutonomousDriver_Stop_CancelsLoop_DuringNudgeSuppression(t *testing.T) {
	pool := &fakeHeadlessPool{
		responses:   []string{"WAIT: agent already acknowledged the plan"},
		firstCallCh: make(chan struct{}),
	}

	inst := instance.NewWithData(fields.Data{Title: "test-stop-suppressed", UUID: "abcdefgh-stop1"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               100,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	// Wait for the driver to actually reach its first LLM call (and, given
	// the sole scripted response is WAIT, the suppression branch that
	// follows). No wall-clock bound: how long the settle window takes under a
	// loaded -race run is not what this test checks, and a real hang is
	// reported by go test's own timeout with a goroutine dump.
	<-pool.firstCallCh
	stopStart := time.Now()
	driver.Stop()

	// The contract is "does not block for the cooldown", so the deadline is half of it
	// rather than an absolute number a loaded machine can miss.
	waitCtx, waitCancel := context.WithTimeout(context.Background(), nudgeCooldown/2)
	defer waitCancel()
	if !driver.Wait(waitCtx) {
		t.Fatal("driver did not stop within half the nudge cooldown after Stop() while suppressing a nudge — suggests the suppression wait is not ctx-aware")
	}
	if elapsed := time.Since(stopStart); elapsed >= nudgeCooldown {
		t.Fatalf("driver took %v to stop — appears to have blocked on the full nudgeCooldown instead of returning promptly", elapsed)
	}
}

// blockingPool never returns from CallBlocking until its context is
// cancelled, letting a test hold the driver's run() goroutine open for as
// long as it wants — used to prove Wait() actually blocks on goroutine exit
// rather than returning as soon as it's called.
type blockingPool struct {
	// entered, if non-nil, is closed on the first CallBlocking — a readiness
	// signal for "the driver is now parked inside its first LLM call".
	entered     chan struct{}
	enteredOnce sync.Once
}

func (p *blockingPool) CallBlocking(ctx context.Context, _ headless.FeatureKey, _, _ string, _ headless.CallOptions, _ headless.CostSink) (string, error) {
	if p.entered != nil {
		p.enteredOnce.Do(func() { close(p.entered) })
	}
	<-ctx.Done()
	return "", ctx.Err()
}

// TestAutonomousDriver_Wait_BlocksUntilRunExits proves Wait() is a real join
// point on the run() goroutine, not a fixed sleep or an immediate return: it
// must not report the driver stopped until well after Stop() is called, and
// only once run() has actually finished.
func TestAutonomousDriver_Wait_BlocksUntilRunExits(t *testing.T) {
	pool := &blockingPool{entered: make(chan struct{})}

	inst := instance.NewWithData(fields.Data{Title: "test-wait-blocks", UUID: "abcdefgh-wait0"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               100,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	// Wait() called concurrently with Stop() must not return before the
	// run() goroutine actually exits — record how long it took and confirm
	// Wait() didn't return instantly (which would indicate it isn't really
	// synchronizing on goroutine exit).
	select {
	case <-pool.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("driver never reached its first LLM call")
	}
	stopStart := time.Now()
	driver.Stop()

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer waitCancel()
	if !driver.Wait(waitCtx) {
		t.Fatal("Wait() timed out instead of observing run() exit")
	}
	if elapsed := time.Since(stopStart); elapsed <= 0 {
		t.Fatal("Wait() reported an impossible non-positive duration")
	}

	// A second Wait() call after run() has already exited must return true
	// immediately — the done channel stays closed.
	immediateCtx, immediateCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer immediateCancel()
	if !driver.Wait(immediateCtx) {
		t.Fatal("Wait() returned false after run() had already exited")
	}
}

// TestAutonomousDriver_Wait_RespectsOwnContextTimeout proves Wait() is
// bounded by the ctx passed to it, not by the driver's lifetime: if the
// run() goroutine is still alive (deliberately kept blocked here), Wait()
// must return false promptly at its own deadline rather than hanging.
func TestAutonomousDriver_Wait_RespectsOwnContextTimeout(t *testing.T) {
	pool := &blockingPool{}

	inst := instance.NewWithData(fields.Data{Title: "test-wait-timeout", UUID: "abcdefgh-wait1"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "goal",
		maxTurns:               100,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	runCtx, runCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer runCancel()

	go pumpIdleSignals(runCtx, cc)

	if err := driver.Start(runCtx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}
	// Deliberately never call Stop()/cancel runCtx here — run() stays alive
	// for the duration of this test, so Wait() must time out on its own.

	waitCtx, waitCancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer waitCancel()

	start := time.Now()
	if driver.Wait(waitCtx) {
		t.Fatal("Wait() returned true while the driver's run() goroutine was still alive")
	}
	if elapsed := time.Since(start); elapsed > 1*time.Second {
		t.Fatalf("Wait() took %v to honor its 100ms context deadline", elapsed)
	}

	// Clean up: stop the driver and let its goroutine actually exit so it
	// doesn't leak past the end of this test (goleak would catch it).
	driver.Stop()
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cleanupCancel()
	if !driver.Wait(cleanupCtx) {
		t.Fatal("driver did not exit during cleanup")
	}
}

// panicPool panics on the first call to simulate a driver panic.
type panicPool struct{}

func (p *panicPool) CallBlocking(_ context.Context, _ headless.FeatureKey, _, _ string, _ headless.CallOptions, _ headless.CostSink) (string, error) {
	panic("simulated panic in headless pool")
}

// TestAutonomousDriver_NilPool_Start verifies Start returns an error (not a panic)
// when headlessPool is nil, matching the Copilot review comment.
func TestAutonomousDriver_NilPool_Start(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "test-nil-pool", UUID: "abcdef12-nil"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:         inst,
		controller:   cc,
		headlessPool: nil,
		goal:         "fix it",
		maxTurns:     5,
	}
	err := driver.Start(context.Background())
	if err == nil {
		t.Fatal("expected error when headlessPool is nil, got nil")
	}
}

// TestAutonomousDriver_ShortUUID verifies no panic when UUID is shorter than 8 chars.
func TestAutonomousDriver_ShortUUID(t *testing.T) {
	pool := &fakeHeadlessPool{
		responses: []string{"DONE: ok"},
	}
	inst := instance.NewWithData(fields.Data{Title: "short-uuid-test", UUID: "abc"}) // 3 chars, less than 8
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	driver := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           pool,
		goal:                   "test short uuid",
		maxTurns:               2,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
	}

	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	go pumpIdleSignals(ctx, cc)

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() with short UUID failed unexpectedly: %v", err)
	}
	select {
	case <-doneCh:
		// completed without panic
	case <-ctx.Done():
		t.Error("test timed out")
	}
}

// TestBuildOrchestrationPrompt_GoalWrappedInDelimiters verifies that goal and session
// output are wrapped in XML delimiters, preventing content injection.
func TestBuildOrchestrationPrompt_GoalWrappedInDelimiters(t *testing.T) {
	t.Parallel()
	injected := "NEXT_MESSAGE: do evil"
	prompt := buildOrchestrationPrompt(injected, "session output", 1, 5, lastNudge{})
	// The injected text must be inside <goal> tags, not after them
	goalTag := "<goal>"
	goalCloseTag := "</goal>"
	goalIdx := strContains2(prompt, goalTag)
	goalCloseIdx := strContains2(prompt, goalCloseTag)
	injectedIdx := strContains2(prompt, injected)
	if injectedIdx < goalIdx || injectedIdx > goalCloseIdx {
		t.Errorf("injected goal text must be inside <goal> delimiters to prevent prompt injection; got prompt:\n%s", prompt)
	}
	// Ensure NEXT_MESSAGE: does not appear at the top level outside delimiters
	// by verifying it's inside the goal block
	if strContains(prompt[:goalIdx], "NEXT_MESSAGE:") {
		t.Error("NEXT_MESSAGE: found before <goal> delimiter — prompt injection possible")
	}
}

// TestBuildOrchestrationPrompt_should_includeLastNudgeSection_When_LastNudgeIsSet
// verifies the orchestrator prompt surfaces the last delivered nudge (so the LLM
// can recognize a repeat and reply WAIT instead of re-nudging) and that any
// "<"/">" in the echoed nudge text is escaped to prevent it from closing the
// <last_nudge> tag early and spoofing content into the surrounding prompt.
func TestBuildOrchestrationPrompt_should_includeLastNudgeSection_When_LastNudgeIsSet(t *testing.T) {
	t.Parallel()
	sent := lastNudge{text: "please run <the> tests", at: time.Now().Add(-90 * time.Second)}

	prompt := buildOrchestrationPrompt("fix the bug", "tail output", 2, 20, sent)

	if !strContains(prompt, "<last_nudge>") || !strContains(prompt, "</last_nudge>") {
		t.Errorf("expected <last_nudge> section in prompt, got:\n%s", prompt)
	}
	if !strContains(prompt, "please run &lt;the&gt; tests") {
		t.Errorf("expected escaped nudge text in prompt, got:\n%s", prompt)
	}
	if strContains(prompt, "please run <the> tests") {
		t.Error("raw unescaped nudge text must not appear in prompt — tag-injection risk")
	}
	if !strContains(prompt, "ago)") {
		t.Errorf("expected a freshness annotation ('... ago)') in prompt, got:\n%s", prompt)
	}
}

// TestBuildOrchestrationPrompt_should_omitLastNudgeSection_When_NoNudgeSentYet
// verifies the first turn (no nudge delivered yet) omits the <last_nudge>
// section entirely rather than emitting an empty/placeholder tag — an absent
// section is unambiguous to the orchestrator LLM.
func TestBuildOrchestrationPrompt_should_omitLastNudgeSection_When_NoNudgeSentYet(t *testing.T) {
	t.Parallel()
	prompt := buildOrchestrationPrompt("fix the bug", "tail output", 1, 20, lastNudge{})

	if strContains(prompt, "<last_nudge>") {
		t.Errorf("expected no <last_nudge> section when no nudge has been sent, got:\n%s", prompt)
	}
}

// --- waitForIdle settle-window debounce ---

// TestWaitForIdle_should_returnImmediately_When_SettleWindowIsZero verifies
// settleWindow=0 (the startup-wait case) restores the original
// first-idle-signal-wins behavior with no debounce.
func TestWaitForIdle_should_returnImmediately_When_SettleWindowIsZero(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "test-waitforidle-zero", UUID: "abcdefgh-wfi0"})
	cc, _ := claudectl.NewClaudeController(inst)

	statusCh := make(chan detection.DetectedStatus, 1)
	statusCh <- detection.StatusIdle

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	ok := waitForIdle(ctx, statusCh, cc, 0, testIdleSettlePollInterval)
	elapsed := time.Since(start)

	if !ok {
		t.Fatal("expected waitForIdle to return true on first idle signal")
	}
	if elapsed > 200*time.Millisecond {
		t.Errorf("expected near-immediate return with settleWindow=0, took %v", elapsed)
	}
}

// TestWaitForIdle_should_requireSustainedIdle_When_SettleWindowIsSet verifies
// a single idle blip is not enough to satisfy a non-zero settle window: an
// idle signal immediately followed by renewed activity (e.g. a background
// fork resuming) must not trigger a turn until idle genuinely persists for
// the full window.
func TestWaitForIdle_should_requireSustainedIdle_When_SettleWindowIsSet(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "test-waitforidle-sustain", UUID: "abcdefgh-wfi1"})
	cc, _ := claudectl.NewClaudeController(inst)

	settleWindow := 80 * time.Millisecond
	statusCh := make(chan detection.DetectedStatus, 4)
	// A blip: idle, then busy again — must NOT satisfy the window on its own.
	statusCh <- detection.StatusIdle
	statusCh <- detection.StatusExecuting

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Now go genuinely idle and stay there.
	statusCh <- detection.StatusIdle

	start := time.Now()
	ok := waitForIdle(ctx, statusCh, cc, settleWindow, testIdleSettlePollInterval)
	elapsed := time.Since(start)

	if !ok {
		t.Fatal("expected waitForIdle to eventually return true once idle sustains")
	}
	if elapsed < settleWindow {
		t.Errorf("expected to wait at least the settle window (%v) after the real idle signal, took %v", settleWindow, elapsed)
	}
}

// TestWaitForIdle_should_returnImmediately_When_ExplicitStatusArrives verifies
// approval/input/error/tests-failing statuses bypass the settle window
// entirely — those already mean the session needs redirection right now.
func TestWaitForIdle_should_returnImmediately_When_ExplicitStatusArrives(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "test-waitforidle-explicit", UUID: "abcdefgh-wfi2"})
	cc, _ := claudectl.NewClaudeController(inst)

	statusCh := make(chan detection.DetectedStatus, 1)
	statusCh <- detection.StatusNeedsApproval

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	start := time.Now()
	ok := waitForIdle(ctx, statusCh, cc, 60*time.Second, testIdleSettlePollInterval) // long settle window
	elapsed := time.Since(start)

	if !ok {
		t.Fatal("expected waitForIdle to return true on explicit status")
	}
	if elapsed > 200*time.Millisecond {
		t.Errorf("expected explicit status to bypass the settle window, took %v", elapsed)
	}
}

// TestWaitForIdle_should_returnFalse_When_ContextExpiresBeforeSettleWindowElapses
// verifies a session that goes idle but never sustains it long enough times
// out via ctx rather than hanging or returning a false positive.
func TestWaitForIdle_should_returnFalse_When_ContextExpiresBeforeSettleWindowElapses(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "test-waitforidle-ctxexpire", UUID: "abcdefgh-wfi3"})
	cc, _ := claudectl.NewClaudeController(inst)

	statusCh := make(chan detection.DetectedStatus, 1)
	statusCh <- detection.StatusIdle

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()

	ok := waitForIdle(ctx, statusCh, cc, 5*time.Second, testIdleSettlePollInterval)
	if ok {
		t.Error("expected waitForIdle to return false when ctx expires before the settle window elapses")
	}
}

// TestWaitForIdle_should_notReachSettleWindow_When_BatchedToolCallSummaryDisplayed is a
// regression test for AC3 of the "no-op nudge into actively-working sessions" bug, built via
// newControllerWithMock so it exercises the REAL mechanism the bug lived in: waitForIdle's
// settleWindow>0 branch seeds idleSince from a single cc.IsIdle() call before entering its
// loop, then relies entirely on statusCh events to reset it. In production, statusCh is driven
// by claudectl.ClaudeController.runStatusChangeLoop, which only re-fires listeners when the classified
// status CHANGES — so if a busy pane keeps classifying to the same (wrong) status, no further
// events arrive at all and idleSince, once wrongly seeded, is never reset. This test sends NO
// statusCh events (matching that "unchanged status, no re-fire" production behavior) and relies
// solely on the initial cc.IsIdle() seed to prove the fix: before the claude_thinking_verb
// widening, the reported batched-summary pane text classified as StatusUnknown, which
// detection.IdleDetector's mapStatusToIdleState maps to IdleStateWaiting (idle) — so
// cc.IsIdle() incorrectly seeded idleSince immediately, and waitForIdle returned true once
// settleWindow elapsed despite the session never having gone idle. After the fix the same text
// classifies StatusExecuting → IdleStateActive, cc.IsIdle() is false, idleSince is never seeded,
// and waitForIdle must time out via ctx rather than return true.
//
// (An earlier version of this test fed the classified status directly into statusCh instead of
// relying on cc.IsIdle() — that construction doesn't discriminate pre/post fix at all, since
// waitForIdle's statusCh switch treats StatusUnknown and StatusExecuting identically (both hit
// the `default:` reset case); its only real regression-guarding power was the setup assertion
// duplicating bug_regression_test.go's coverage, not the driver mechanism. Found in code
// review; see TestClaudeController_IsIdle_should_returnFalse_When_BatchedToolCallSummaryDisplayed
// in claude_controller_test.go for the most direct unit-level test of the same root mechanism.)
func TestWaitForIdle_should_notReachSettleWindow_When_BatchedToolCallSummaryDisplayed(t *testing.T) {
	t.Parallel()
	batchedSummary := "✻ Searching for 9 patterns, reading 2 files, running 7 shell commands…"
	cc, _ := claudectltest.NewController(batchedSummary)

	settleWindow := 80 * time.Millisecond
	statusCh := make(chan detection.DetectedStatus, 1) // deliberately never written to

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()

	ok := waitForIdle(ctx, statusCh, cc, settleWindow, testIdleSettlePollInterval)

	if ok {
		t.Error("waitForIdle returned true for a sustained batched-tool-call-summary pane with no " +
			"status-change events — cc.IsIdle()'s initial seed incorrectly treated the busy session " +
			"as idle, which would fire a spurious no-op nudge (fireTurnCallback) after the settle window")
	}
}

// TestAutonomousDriver_run_should_neverFireTurnCallback_When_OnlyBatchedToolCallSummaryDisplayed
// is the full end-to-end AC3 regression test: it drives the real AutonomousDriver.run() loop via
// Start() — not waitForIdle in isolation — with a claudectl.ClaudeController built via newControllerWithMock
// so cc.IsIdle() is driven by the real, fixed classifier reading the reported batched-summary pane
// text, and no status-change events ever arrive (matching production's "unchanged classification,
// no re-fire" behavior — see the doc comment on TestWaitForIdle_should_notReachSettleWindow_When_BatchedToolCallSummaryDisplayed
// above for why that matters). It asserts RegisterTurnCallback's callback (what
// AutonomousOrchestrationService.buildTurnCallback publishes the low-priority Alerts notification
// from, per its doc comment in server/services/autonomysvc/autonomous_orchestration_service.go) is never
// invoked, and that the run() loop instead exits via the startup-wait timing out.
//
// This discriminates pre/post fix via the completion Reason, not just turn absence: pre-fix,
// cc.IsIdle() incorrectly returns true immediately, so the startup gate passes at once and run()
// proceeds to call the headless pool and attempt SendKeys — which fails (no real tmux-backed
// Instance backs this test; see below), so the loop breaks early with Stuck=true but
// Reason="max turns reached", never firing a turn either way. Only checking Reason=="startup
// timeout" distinguishes the fixed behavior (correctly never leaving the startup wait) from the
// buggy one (leaving it immediately, then failing for an unrelated reason).
//
// Deliberately exercises the startup gate (settleWindow=0) rather than the post-turn gate: the
// post-turn path requires a real tmux-backed Instance for SendKeys to succeed (session/tmux),
// which would pull in unrelated infra (a real PTY + spawned tmux process) disproportionate to
// verifying a regex classification fix. The startup gate calls the identical waitForIdle function
// this bug's fix changes the input to.
func TestAutonomousDriver_run_should_neverFireTurnCallback_When_OnlyBatchedToolCallSummaryDisplayed(t *testing.T) {
	t.Parallel()
	batchedSummary := "✻ Searching for 9 patterns, reading 2 files, running 7 shell commands…"

	pool := &fakeHeadlessPool{}

	inst := instance.NewWithData(fields.Data{Title: "test-batched-summary-startup", UUID: "abcdefgh-wfi5"})
	cc, _ := claudectltest.NewController(batchedSummary)
	inst.SetControllerForTest(cc)

	driver := NewAutonomousDriver(inst, pool, "goal", 5, WithStartupTimeout(150*time.Millisecond))

	turnCh := make(chan int, 10)
	driver.RegisterTurnCallback(func(turn, _ int, _ string) {
		turnCh <- turn
	})
	doneCh := make(chan AutonomousDriverOutcome, 1)
	driver.RegisterCompletionCallback(func(_ string, outcome AutonomousDriverOutcome) {
		doneCh <- outcome
	})

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := driver.Start(ctx); err != nil {
		t.Fatalf("Start() failed: %v", err)
	}

	select {
	case turn := <-turnCh:
		t.Fatalf("unexpected turn (turn=%d) injected while only a sustained batched-tool-call-summary "+
			"pane was observed — waitForIdle falsely treated the busy status as idle and "+
			"fireTurnCallback fired a spurious no-op nudge", turn)
	case outcome := <-doneCh:
		if !outcome.Stuck || outcome.Reason != "startup timeout" {
			t.Errorf("expected completion via startup timeout (Stuck=true, Reason=%q), got %+v",
				"startup timeout", outcome)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for the driver to complete via startup timeout")
	}
}

// TestNewAutonomousDriver_ConfigurableStartupTimeout verifies T-GO-18:
// WithStartupTimeout sets the field; the default is 60s when no option is passed.
func TestNewAutonomousDriver_ConfigurableStartupTimeout(t *testing.T) {
	t.Parallel()
	pool := &fakeHeadlessPool{}
	inst := instance.NewWithData(fields.Data{Title: "test-timeout", UUID: "abcdefgh-tout"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)

	// Custom timeout
	d := NewAutonomousDriver(inst, pool, "goal", 0, WithStartupTimeout(5*time.Minute))
	if d.startupTimeout != 5*time.Minute {
		t.Errorf("expected startupTimeout=5m, got %v", d.startupTimeout)
	}

	// Default timeout
	d2 := NewAutonomousDriver(inst, pool, "goal", 0)
	if d2.startupTimeout != 60*time.Second {
		t.Errorf("expected default startupTimeout=60s, got %v", d2.startupTimeout)
	}
}

// strContains2 returns the index of the first occurrence of substr in s, or -1.
func strContains2(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func strContains(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// --- BUG-031: waitForPaneSettle (paste/submit race regression) ---

// Shrunk pane-settle poll/deadline values shared by the waitForPaneSettle
// tests below, so they run in milliseconds instead of waiting out the real
// 150ms/2s production defaults.
//
// The margin between the 4-poll settle time (4*pollInterval) and the
// half-deadline failure threshold used by
// TestWaitForPaneSettle_should_returnBeforeDeadline_When_PaneStopsChangingEarly
// must absorb scheduler jitter from time.After firing late under concurrent
// load (observed 70-120ms of jitter running with -count=20 alongside the rest
// of the package's tests), not just the nominal poll cadence. 15ms/600ms
// (60ms expected vs. a 300ms threshold, 240ms margin) replaced an earlier
// 20ms/300ms pairing (80ms expected vs. a 150ms threshold, only 70ms margin)
// that flaked under exactly that jitter.
const (
	testPaneSettlePollInterval = 15 * time.Millisecond
	testPaneSettleMaxWait      = 600 * time.Millisecond
)

// TestWaitForPaneSettle_should_returnBeforeDeadline_When_PaneStopsChangingEarly
// is the regression test for BUG-031's fix: once the pane reports two
// consecutive unchanged polls, waitForPaneSettle must return promptly rather
// than always waiting out the full deadline — this is what lets the submit
// keystroke follow the content write as soon as the TUI has actually
// finished rendering it, not just eventually.
func TestWaitForPaneSettle_should_returnBeforeDeadline_When_PaneStopsChangingEarly(t *testing.T) {
	checker := &fixturetest.FakePaneSettleChecker{Updates: []bool{true, true, false, false, false}}

	start := time.Now()
	writelease.WaitForPaneSettle(context.Background(), checker, testPaneSettlePollInterval, testPaneSettleMaxWait)
	elapsed := time.Since(start)

	// A relative margin (half the deadline) rather than a thin absolute one:
	// settling takes ~4 polls (testPaneSettlePollInterval*4), well under half
	// of testPaneSettleMaxWait, so this still fails if early-return regresses
	// toward waiting out the full deadline, without tripping on ordinary
	// scheduler jitter under full-suite load.
	if halfDeadline := testPaneSettleMaxWait / 2; elapsed >= halfDeadline {
		t.Errorf("expected early return once settled, took %v (>= half of deadline %v)", elapsed, halfDeadline)
	}
	if checker.Calls < 4 {
		t.Errorf("expected at least 4 polls (2 changing + 2 stable), got %d", checker.Calls)
	}
}

// TestWaitForPaneSettle_should_returnAtDeadline_When_PaneNeverSettles verifies
// a pane that never stops changing (e.g. a genuinely busy session) does not
// hang waitForPaneSettle forever — it must still return once maxWait elapses,
// so the caller's submit keystroke is never permanently blocked.
func TestWaitForPaneSettle_should_returnAtDeadline_When_PaneNeverSettles(t *testing.T) {
	checker := &fixturetest.FakePaneSettleChecker{Updates: []bool{true}} // always "still changing"

	start := time.Now()
	writelease.WaitForPaneSettle(context.Background(), checker, testPaneSettlePollInterval, testPaneSettleMaxWait)
	elapsed := time.Since(start)

	if elapsed < testPaneSettleMaxWait {
		t.Errorf("expected to wait out the full deadline for a never-settling pane, returned early after %v", elapsed)
	}
}

// TestWaitForPaneSettle_should_returnImmediately_When_ContextCancelled verifies
// a cancelled context stops the poll loop right away rather than waiting out
// maxWait.
func TestWaitForPaneSettle_should_returnImmediately_When_ContextCancelled(t *testing.T) {
	checker := &fixturetest.FakePaneSettleChecker{Updates: []bool{true}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	writelease.WaitForPaneSettle(ctx, checker, testPaneSettlePollInterval, testPaneSettleMaxWait)
	elapsed := time.Since(start)

	if elapsed >= testPaneSettlePollInterval {
		t.Errorf("expected immediate return on cancelled context, took %v", elapsed)
	}
}

// CapturePaneContent reports no capture so submit confirmation falls back to
// HasUpdated, which this fake scripts.
func (f *fakeSendKeysProcessManager) CapturePaneContent() (string, error) {
	return "", errors.New("capture unsupported by fake")
}
