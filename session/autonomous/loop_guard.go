package autonomous

import (
	"context"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudehistory"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/driver"
	"github.com/tstapler/stapler-squad/session/nudgeoutcomes"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	loopFingerprintCap = 20
	loopErrorCap       = 10
)

// loopSteerText is typed once into a looping session before the driver parks it.
const loopSteerText = "You appear to be repeating the same action or hitting the same error without making progress. " +
	"Stop and try a different approach: re-read the failing output, form a new hypothesis, and change what you do next. " +
	"If you are truly blocked, call report_blocked instead of retrying."

// ToolUseSource returns the session's most recent tool calls, oldest first.
type ToolUseSource func(ctx context.Context, n int) ([]claudeproc.ToolUseBlock, error)

// WithLoopDetection sets the stuck-loop thresholds the driver trips on. Callers
// pass config's LoopThresholdsOrDefault(); a driver built without this option
// uses those same defaults.
func WithLoopDetection(t config.LoopThresholds) DriverOption {
	return func(d *AutonomousDriver) { d.loopThresholds = t }
}

// WithToolUseSource overrides where the driver reads tool calls from (tests).
func WithToolUseSource(src ToolUseSource) DriverOption {
	return func(d *AutonomousDriver) { d.toolUses = src }
}

// loopWindow is the driver's sliding window of recent tool-call fingerprints and
// error strings. seenID is the newest tool_use already folded in, so re-reading
// the conversation file never double-counts a call.
type loopWindow struct {
	fingerprints   []string
	errors         []string
	seenID         string
	steerDelivered bool
}

func appendCapped(s []string, v string, max int) []string {
	s = append(s, v)
	if len(s) > max {
		s = s[len(s)-max:]
	}
	return s
}

// observe folds in the blocks newer than seenID.
func (w *loopWindow) observe(blocks []claudeproc.ToolUseBlock) {
	start := 0
	for i, b := range blocks {
		if b.ID == w.seenID {
			start = i + 1
		}
	}
	for _, b := range blocks[start:] {
		if b.Pending {
			break // result not written yet; fold it in on a later read
		}
		w.fingerprints = appendCapped(w.fingerprints, driver.ActionFingerprint(b.Name, b.InputHash, b.ResultHash), loopFingerprintCap)
		if b.IsError {
			w.errors = appendCapped(w.errors, b.Name+"\x00"+b.InputHash+"\x00"+b.ResultHash, loopErrorCap)
		} else {
			w.errors = nil // errors must be consecutive to count as a loop
		}
		w.seenID = b.ID
	}
}

// reset forgets the window after a steer so the agent gets a fresh chance to
// change course; seenID is kept so old calls are not re-read.
func (w *loopWindow) reset() {
	w.fingerprints, w.errors = nil, nil
}

func (w *loopWindow) tripped(t config.LoopThresholds) (string, bool) {
	switch {
	case driver.IsIdenticalActionLoop(w.fingerprints, t.IdenticalAction):
		return "identical_action", true
	case driver.IsIdenticalErrorLoop(w.errors, t.IdenticalError):
		return "identical_error", true
	case driver.IsPingPongLoop(w.fingerprints, t.PingPong):
		return "ping_pong", true
	}
	return "", false
}

func (d *AutonomousDriver) readToolUses(ctx context.Context, n int) ([]claudeproc.ToolUseBlock, error) {
	if d.toolUses != nil {
		return d.toolUses(ctx, n)
	}
	path, err := claudehistory.FindConversationFilePath(ctx, d.inst.GetStableID())
	if err != nil {
		return nil, err
	}
	return claudeproc.ReadLastNToolUseBlocks(path, n)
}

func (d *AutonomousDriver) effectiveLoopThresholds() config.LoopThresholds {
	if t := d.loopThresholds; t.IdenticalAction > 0 && t.IdenticalError > 0 && t.PingPong > 0 {
		return t
	}
	return config.RetryPolicyConfig{}.LoopThresholdsOrDefault()
}

type loopVerdict int

const (
	loopNone loopVerdict = iota
	loopSteered
	loopPark
)

// checkLoop runs the detector once at a turn boundary. The first trip types the
// changed-approach steer (loopSteered); a trip after a delivered steer returns
// loopPark and the caller stops the run. Read or steer failures never stop the
// driver: detection is best effort.
func (d *AutonomousDriver) checkLoop(ctx context.Context, w *loopWindow) (loopVerdict, string) {
	if d.inst.IsArchived() {
		return loopNone, ""
	}
	blocks, err := d.readToolUses(ctx, loopFingerprintCap)
	if err != nil {
		log.Debug("AutonomousDriver: loop detector could not read tool calls", "session", d.inst.Snapshot().Title, "err", err)
		return loopNone, ""
	}
	w.observe(blocks)
	kind, ok := w.tripped(d.effectiveLoopThresholds())
	if !ok {
		return loopNone, ""
	}
	if w.steerDelivered {
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindLoop, nudgeoutcomes.NudgeOutcomeFailed, d.inst.UUID)
		log.Warn("AutonomousDriver: loop persisted after steer, parking", "session", d.inst.Snapshot().Title, "pattern", kind)
		return loopPark, kind
	}
	if d.steerLoop(ctx) {
		w.steerDelivered = true
		w.reset()
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindLoop, nudgeoutcomes.NudgeOutcomeDelivered, d.inst.UUID)
		log.Warn("AutonomousDriver: loop detected, steered", "session", d.inst.Snapshot().Title, "pattern", kind)
		return loopSteered, kind
	}
	nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindLoop, nudgeoutcomes.NudgeOutcomeLeaseBusy, d.inst.UUID)
	return loopNone, ""
}

func (d *AutonomousDriver) steerLoop(ctx context.Context) bool {
	wait := d.turnLeaseWait
	if wait <= 0 {
		wait = writelease.AutonomousTurnLeaseWait
	}
	lease, err := d.inst.AcquireTerminalWriteLease(ctx, writelease.LeaseWriterAutonomous, wait)
	if err != nil {
		log.Warn("AutonomousDriver: loop steer could not get write lease", "session", d.inst.Snapshot().Title, "err", err)
		return false
	}
	if err := writelease.SubmitDriverContent(ctx, d.inst, lease, loopSteerText, d.paneSettlePollInterval, d.paneSettleMaxWait); err != nil {
		log.Warn("AutonomousDriver: loop steer failed", "session", d.inst.Snapshot().Title, "err", err)
		return false
	}
	return true
}
