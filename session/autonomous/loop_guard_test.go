package autonomous

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func identicalBlocks(n int) []claudeproc.ToolUseBlock {
	out := make([]claudeproc.ToolUseBlock, n)
	for i := range out {
		out[i] = claudeproc.ToolUseBlock{ID: fmt.Sprintf("t%03d", i), Name: "Bash", InputJSON: `{"command":"make test"}`, Result: "FAIL", InputHash: "i", ResultHash: "r"}
	}
	return out
}

func TestLoopWindow_should_notDoubleCount_When_SameBlocksReread(t *testing.T) {
	t.Parallel()
	var w loopWindow
	blocks := identicalBlocks(3)
	w.observe(blocks)
	w.observe(blocks)
	if len(w.fingerprints) != 3 {
		t.Fatalf("fingerprints = %d, want 3", len(w.fingerprints))
	}
}

func TestLoopWindow_should_capRings(t *testing.T) {
	t.Parallel()
	var w loopWindow
	blocks := identicalBlocks(40)
	for i := range blocks {
		blocks[i].IsError = true
	}
	w.observe(blocks)
	if len(w.fingerprints) != loopFingerprintCap || len(w.errors) != loopErrorCap {
		t.Fatalf("rings = %d/%d, want %d/%d", len(w.fingerprints), len(w.errors), loopFingerprintCap, loopErrorCap)
	}
}

func TestWithLoopDetection_should_reachDetector_When_ConfiguredThresholdsSet(t *testing.T) {
	t.Parallel()
	want := config.LoopThresholds{IdenticalAction: 2, IdenticalError: 2, PingPong: 4}
	d := &AutonomousDriver{}
	WithLoopDetection(want)(d)
	if got := d.effectiveLoopThresholds(); got != want {
		t.Fatalf("effective thresholds = %+v, want %+v", got, want)
	}
	if got := (&AutonomousDriver{}).effectiveLoopThresholds(); got != (config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}) {
		t.Fatalf("default thresholds = %+v", got)
	}
}

func runLoopDriver(t *testing.T, thresholds config.LoopThresholds, src ToolUseSource) (AutonomousDriverOutcome, []string) {
	t.Helper()
	inst := instance.NewWithData(fields.Data{Title: "test-loop", UUID: "abcdefgh-9999"})
	cc, _ := claudectl.NewClaudeController(inst)
	inst.SetControllerForTest(cc)
	fakePM := &fakeSendKeysProcessManager{}
	inst.SetProcessManagerForTest(fakePM)
	inst.MarkStarted()

	d := &AutonomousDriver{
		inst:                   inst,
		controller:             cc,
		headlessPool:           &fakeHeadlessPool{responses: []string{"WAIT"}},
		goal:                   "fix everything",
		maxTurns:               10,
		idleSettlePollInterval: testIdleSettlePollInterval,
		idleSettleWindow:       testIdleSettleWindow,
		paneSettlePollInterval: testPaneSettlePollInterval,
		paneSettleMaxWait:      testPaneSettleMaxWait,
	}
	WithLoopDetection(thresholds)(d)
	WithToolUseSource(src)(d)

	doneCh := make(chan AutonomousDriverOutcome, 1)
	d.RegisterCompletionCallback(func(_ string, o AutonomousDriverOutcome) { doneCh <- o })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	go pumpIdleSignals(ctx, cc)
	if err := d.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case o := <-doneCh:
		return o, fakePM.recorded()
	case <-ctx.Done():
		t.Fatal("timed out waiting for driver completion")
		return AutonomousDriverOutcome{}, nil
	}
}

// Integration: a session that keeps repeating is steered once, then parked.
func TestAutonomousDriver_run_should_steerOnceThenPark_When_ToolCallsKeepRepeating(t *testing.T) {
	t.Parallel()
	calls := 0
	src := func(context.Context, int) ([]claudeproc.ToolUseBlock, error) {
		calls++
		return identicalBlocks(4 * (calls - 1)), nil // first read primes; then 4 new identical calls per check
	}
	outcome, sent := runLoopDriver(t, config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}, src)

	if outcome.StopReason != domain.StopReasonLoopDetected {
		t.Fatalf("StopReason = %q, want %q", outcome.StopReason, domain.StopReasonLoopDetected)
	}
	steers := 0
	for _, s := range sent {
		if strings.Contains(s, "repeating the same action") {
			steers++
		}
	}
	if steers != 1 {
		t.Fatalf("steer typed %d times, want 1 (sent=%v)", steers, sent)
	}
}

// A configured threshold lower than the default trips on fewer repeats.
func TestAutonomousDriver_run_should_tripEarly_When_ConfiguredThresholdIsLower(t *testing.T) {
	t.Parallel()
	calls := 0
	src := func(context.Context, int) ([]claudeproc.ToolUseBlock, error) {
		calls++
		return identicalBlocks(2 * (calls - 1)), nil
	}
	outcome, sent := runLoopDriver(t, config.LoopThresholds{IdenticalAction: 2, IdenticalError: 2, PingPong: 4}, src)
	if outcome.StopReason != domain.StopReasonLoopDetected || len(sent) == 0 {
		t.Fatalf("outcome=%+v sent=%v, want loop_detected after a steer", outcome, sent)
	}
}

func TestLoopWindow_should_waitForPendingAndResetErrorsOnSuccess(t *testing.T) {
	t.Parallel()
	var w loopWindow
	blocks := identicalBlocks(3)
	blocks[2].Pending = true
	w.observe(blocks)
	if len(w.fingerprints) != 2 {
		t.Fatalf("pending block folded in: %d", len(w.fingerprints))
	}
	blocks[2].Pending = false
	w.observe(blocks)
	if len(w.fingerprints) != 3 {
		t.Fatalf("completed block not folded in: %d", len(w.fingerprints))
	}

	var e loopWindow
	mk := func(id string, isErr bool) claudeproc.ToolUseBlock {
		return claudeproc.ToolUseBlock{ID: id, Name: "Bash", InputHash: "i", ResultHash: "r", IsError: isErr}
	}
	e.observe([]claudeproc.ToolUseBlock{mk("1", true), mk("2", true), mk("3", false), mk("4", true)})
	if len(e.errors) != 1 {
		t.Fatalf("errors not reset by success: %d", len(e.errors))
	}
}

func TestLoopWindow_tripped_should_reportEachPattern(t *testing.T) {
	t.Parallel()
	th := config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}
	mk := func(id, in string, isErr bool) claudeproc.ToolUseBlock {
		return claudeproc.ToolUseBlock{ID: id, Name: "Bash", InputHash: in, ResultHash: "r", IsError: isErr}
	}
	var errs loopWindow
	errs.observe([]claudeproc.ToolUseBlock{mk("1", "a", true), mk("2", "a", true), mk("3", "a", true)})
	if k, ok := errs.tripped(th); !ok || k != "identical_error" {
		t.Errorf("errors: %q %v", k, ok)
	}
	var pp loopWindow
	var bl []claudeproc.ToolUseBlock
	for i := 0; i < 6; i++ {
		bl = append(bl, mk(fmt.Sprintf("p%d", i), []string{"a", "b"}[i%2], false))
	}
	pp.observe(bl)
	if k, ok := pp.tripped(th); !ok || k != "ping_pong" {
		t.Errorf("ping-pong: %q %v", k, ok)
	}
}

func TestLoopWindow_should_skipOrphanPendingBlock_When_LaterBlocksComplete(t *testing.T) {
	t.Parallel()
	var w loopWindow
	bl := identicalBlocks(3)
	bl[0].Pending = true // interrupted call that never got a result
	w.observe(bl)
	if len(w.fingerprints) != 3 || w.seenID != bl[2].ID {
		t.Fatalf("orphan pending blocked detection: %d %q", len(w.fingerprints), w.seenID)
	}
}

func TestAutonomousDriver_checkLoop_should_ignoreHistoryOnFirstRead(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "prime", UUID: "abcdefgh-0001"})
	d := &AutonomousDriver{inst: inst}
	WithToolUseSource(func(context.Context, int) ([]claudeproc.ToolUseBlock, error) { return identicalBlocks(10), nil })(d)
	var w loopWindow
	if v, _ := d.checkLoop(context.Background(), &w); v != loopNone {
		t.Fatalf("pre-existing history tripped the detector: %v", v)
	}
}

func pollBlocks(n int, name, input string) []claudeproc.ToolUseBlock {
	out := make([]claudeproc.ToolUseBlock, n)
	for i := range out {
		out[i] = claudeproc.ToolUseBlock{ID: fmt.Sprintf("p%03d", i), Name: name, InputJSON: input, Result: "pending", InputHash: "i", ResultHash: "r"}
	}
	return out
}

func TestLoopWindow_should_notTrip_When_AgentPollsWithWaitTools(t *testing.T) {
	t.Parallel()
	cases := []struct{ name, input string }{
		{"Bash", `{"command":"sleep 60 && gh pr checks 1990"}`},
		{"mcp__stapler-squad__wait_for_output", `{}`},
		{"mcp__stapler-squad__wait_for_backlog_event", `{}`},
		{"ScheduleWakeup", `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var w loopWindow
			w.observe(pollBlocks(12, tc.name, tc.input))
			if kind, ok := w.tripped(config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}); ok {
				t.Fatalf("polling tripped as %s", kind)
			}
		})
	}
}

func TestLoopWindow_should_stillTrip_When_NonSleepBashRepeats(t *testing.T) {
	t.Parallel()
	var w loopWindow
	w.observe(pollBlocks(4, "Bash", `{"command":"gh pr checks 1990"}`))
	if _, ok := w.tripped(config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}); !ok {
		t.Fatal("true loop must still trip")
	}
}

func TestLoopWindow_should_resetSteerDelivered_When_AgentMakesSustainedProgress(t *testing.T) {
	t.Parallel()
	var w loopWindow
	w.steerDelivered = true
	blocks := make([]claudeproc.ToolUseBlock, loopHealthyActions)
	for i := range blocks {
		blocks[i] = claudeproc.ToolUseBlock{ID: fmt.Sprintf("h%03d", i), Name: "Edit", InputHash: fmt.Sprint("i", i), ResultHash: "r"}
	}
	w.observe(blocks[:loopHealthyActions-1])
	if !w.steerDelivered {
		t.Fatal("steerDelivered cleared too early")
	}
	w.observe(blocks)
	if w.steerDelivered {
		t.Fatal("steerDelivered should clear after sustained distinct actions")
	}
}

func TestLoopWindow_should_keepSteerDelivered_When_PingPongAfterSteer(t *testing.T) {
	t.Parallel()
	w := loopWindow{steerDelivered: true}
	blocks := make([]claudeproc.ToolUseBlock, 2*loopHealthyActions)
	for i := range blocks {
		blocks[i] = claudeproc.ToolUseBlock{ID: fmt.Sprintf("a%03d", i), Name: "Bash", InputHash: fmt.Sprint("i", i%2), ResultHash: "r"}
	}
	w.observe(blocks)
	if !w.steerDelivered {
		t.Fatal("A,B ping-pong must not re-arm the steer")
	}
}

func TestLoopWindow_should_notTrip_When_LongSleepPollKeepsFailing(t *testing.T) {
	t.Parallel()
	blocks := pollBlocks(6, "Bash", `{"command":"sleep 60 && gh pr checks 1990"}`)
	for i := range blocks {
		blocks[i].IsError = true // gh exits 8 while checks are pending
	}
	var w loopWindow
	w.observe(blocks)
	if kind, ok := w.tripped(config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}); ok {
		t.Fatalf("failing long-sleep poll tripped as %s", kind)
	}
}

func TestLoopWindow_should_rearmOnlyAtFiveDistinct_When_TenActionsSinceSteer(t *testing.T) {
	t.Parallel()
	for distinct, wantDelivered := range map[int]bool{4: true, 5: false} {
		w := loopWindow{steerDelivered: true}
		blocks := make([]claudeproc.ToolUseBlock, loopHealthyActions)
		for i := range blocks {
			blocks[i] = claudeproc.ToolUseBlock{ID: fmt.Sprintf("d%03d", i), Name: "Bash", InputHash: fmt.Sprint("i", i%distinct), ResultHash: "r"}
		}
		w.observe(blocks)
		if w.steerDelivered != wantDelivered {
			t.Errorf("%d distinct: steerDelivered = %v, want %v", distinct, w.steerDelivered, wantDelivered)
		}
	}
}

func TestLoopWindow_should_trip_When_SleepPrefixedCommandKeepsFailing(t *testing.T) {
	t.Parallel()
	blocks := pollBlocks(4, "Bash", `{"command":"sleep 1; curl -f http://down"}`)
	for i := range blocks {
		blocks[i].IsError = true
	}
	var w loopWindow
	w.observe(blocks)
	if _, ok := w.tripped(config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}); !ok {
		t.Fatal("failing sleep-prefixed command must still trip")
	}
}

func TestLoopWindow_should_notExempt_When_SleepOnlyInPathOrDescription(t *testing.T) {
	t.Parallel()
	for _, input := range []string{
		`{"command":"ls /tmp/sleep/"}`,
		`{"command":"make test","description":"sleep 5 then retry"}`,
	} {
		var w loopWindow
		w.observe(pollBlocks(4, "Bash", input))
		if _, ok := w.tripped(config.LoopThresholds{IdenticalAction: 4, IdenticalError: 3, PingPong: 6}); !ok {
			t.Fatalf("%s must not be exempt", input)
		}
	}
}
