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
	calls := 0
	src := func(context.Context, int) ([]claudeproc.ToolUseBlock, error) {
		calls++
		return identicalBlocks(4 * calls), nil // 4 new identical calls between each check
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
	calls := 0
	src := func(context.Context, int) ([]claudeproc.ToolUseBlock, error) {
		calls++
		return identicalBlocks(2 * calls), nil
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
