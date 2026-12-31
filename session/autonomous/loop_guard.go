package autonomous

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/claudehistory"
	"github.com/tstapler/stapler-squad/session/claudeproc"
	"github.com/tstapler/stapler-squad/session/driver"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/nudgeoutcomes"
	"github.com/tstapler/stapler-squad/session/writelease"
)

const (
	loopFingerprintCap = 20
	loopErrorCap       = 10
	// loopHealthyActions is how many consecutive distinct actions re-arm the steer.
	loopHealthyActions = 10
	// loopHealthyDistinct is how many different actions among them count as progress.
	loopHealthyDistinct = 5
)

// loopSteerText is typed once into a looping session before the driver parks it.
const loopSteerText = "You appear to be repeating the same action or hitting the same error without making progress. " +
	"Stop and try a different approach: re-read the failing output, form a new hypothesis, and change what you do next. " +
	"If you are truly blocked, call report_blocked instead of retrying."

var errNoConversationID = errors.New("session has no conversation id")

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
	primed         bool // first read only records where history ends; old calls are not this run's loop
	steerDelivered bool
	sinceSteer     []string // fingerprints folded in since the steer, capped at loopHealthyActions
}

func appendCapped(s []string, v string, limit int) []string {
	s = append(s, v)
	if len(s) > limit {
		s = s[len(s)-limit:]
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
	for i, b := range blocks[start:] {
		if b.Pending && i == len(blocks[start:])-1 {
			break // newest call still running; fold it in once its result is written
		}
		w.seenID = b.ID
		if isWaitCall(b) {
			continue // polling repeats identical calls while waiting on something external
		}
		fp := driver.ActionFingerprint(b.Name, b.InputHash, b.ResultHash)
		w.noteProgress(fp)
		w.fingerprints = appendCapped(w.fingerprints, fp, loopFingerprintCap)
		if b.IsError {
			w.errors = appendCapped(w.errors, b.Name+"\x00"+b.InputHash+"\x00"+b.ResultHash, loopErrorCap)
		} else {
			w.errors = nil // errors must be consecutive to count as a loop
		}
	}
}

// noteProgress clears steerDelivered once the last loopHealthyActions actions
// since the steer hold at least loopHealthyDistinct different fingerprints, so
// an A,B,A,B ping-pong never re-arms but real progress does.
func (w *loopWindow) noteProgress(fp string) {
	if !w.steerDelivered {
		return
	}
	w.sinceSteer = appendCapped(w.sinceSteer, fp, loopHealthyActions)
	if len(w.sinceSteer) < loopHealthyActions {
		return
	}
	distinct := map[string]struct{}{}
	for _, f := range w.sinceSteer {
		distinct[f] = struct{}{}
	}
	if len(distinct) >= loopHealthyDistinct {
		w.steerDelivered, w.sinceSteer = false, nil
	}
}

// sleepCommand matches a Bash command that starts with `sleep N`, not a path or
// description that merely contains the word.
var sleepCommand = regexp.MustCompile(`"command"\s*:\s*"\s*sleep\s+([0-9]+)`)

// minWaitSeconds separates a deliberate wait from a retry backoff: a failing
// `sleep 60 && gh pr checks` is a poll, a failing `sleep 1; curl` is a loop.
const minWaitSeconds = 10

// isWaitCall reports whether b is a deliberate wait or poll: its identical
// repetition is expected and says nothing about progress.
func isWaitCall(b claudeproc.ToolUseBlock) bool {
	if b.Name == "Bash" {
		m := sleepCommand.FindStringSubmatch(b.InputJSON)
		if m == nil {
			return false
		}
		n, err := strconv.Atoi(m[1])
		return err == nil && (!b.IsError || n >= minWaitSeconds)
	}
	if b.IsError {
		return false // a failing poll is a real loop signal
	}
	switch b.Name {
	case "ScheduleWakeup":
		return true
	}
	return strings.HasSuffix(b.Name, "wait_for_output") || strings.HasSuffix(b.Name, "wait_for_backlog_event")
}

// reset forgets the window after a steer so the agent gets a fresh chance to
// change course; seenID is kept so old calls are not re-read.
func (w *loopWindow) reset() {
	w.fingerprints, w.errors, w.sinceSteer = nil, nil, nil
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
	id := d.inst.GetStableID()
	if id == "" {
		return nil, errNoConversationID // an empty ID would match any conversation file
	}
	if d.loopFilePath != "" {
		if blocks, err := claudeproc.ReadLastNToolUseBlocks(d.loopFilePath, n); err == nil {
			return blocks, nil
		}
		d.loopFilePath = ""
	}
	path, err := claudehistory.FindConversationFilePath(ctx, id)
	if err != nil {
		return nil, err
	}
	d.loopFilePath = path
	return claudeproc.ReadLastNToolUseBlocks(path, n)
}

func (d *AutonomousDriver) effectiveLoopThresholds() config.LoopThresholds {
	def := config.RetryPolicyConfig{}.LoopThresholdsOrDefault()
	t := d.loopThresholds
	if t.IdenticalAction <= 0 {
		t.IdenticalAction = def.IdenticalAction
	}
	if t.IdenticalError <= 0 {
		t.IdenticalError = def.IdenticalError
	}
	if t.PingPong <= 0 {
		t.PingPong = def.PingPong
	}
	return t
}

type loopVerdict int

const (
	loopNone loopVerdict = iota
	loopSteered
	loopPark
	loopUnsent
)

// checkLoop runs the detector once at a turn boundary. The first trip types the
// changed-approach steer (loopSteered); a trip after a delivered steer returns
// loopPark and the caller stops the run. Read or steer failures never stop the
// driver: detection is best effort.
func (d *AutonomousDriver) checkLoop(ctx context.Context, w *loopWindow) (loopVerdict, string) {
	if d.inst.IsArchived() || ctx.Err() != nil {
		return loopNone, ""
	}
	blocks, err := d.readToolUses(ctx, loopFingerprintCap)
	if err != nil {
		log.Debug("AutonomousDriver: loop detector could not read tool calls", "session", d.inst.Snapshot().Title, "err", err)
		return loopNone, ""
	}
	if !w.primed {
		w.primed = true
		if n := len(blocks); n > 0 {
			w.seenID = blocks[n-1].ID
		}
		return loopNone, ""
	}
	w.observe(blocks)
	kind, ok := w.tripped(d.effectiveLoopThresholds())
	if !ok {
		return loopNone, ""
	}
	if w.steerDelivered {
		// Parking is deliberate, not a failed nudge: no outcome is recorded.
		log.Warn("AutonomousDriver: loop persisted after steer, parking", "session", d.inst.Snapshot().Title, "pattern", kind)
		return loopPark, kind
	}
	steered, leaseErr, unsent := d.steerLoop(ctx)
	if unsent {
		instance.ReportUnsentText(d.inst, "autonomous run stopped")
		return loopUnsent, kind
	}
	if steered {
		w.steerDelivered = true
		w.reset()
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindLoop, nudgeoutcomes.NudgeOutcomeDelivered, d.inst.UUID)
		log.Warn("AutonomousDriver: loop detected, steered", "session", d.inst.Snapshot().Title, "pattern", kind)
		return loopSteered, kind
	}
	if ctx.Err() == nil {
		outcome := nudgeoutcomes.NudgeOutcomeFailed
		if leaseErr {
			outcome = nudgeoutcomes.NudgeOutcomeLeaseBusy
		}
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindLoop, outcome, d.inst.UUID)
	}
	return loopNone, ""
}

// steerLoop types the steer prompt. leaseFailed separates "could not get the
// write lease" from a submit failure so the outcome counter stays accurate.
func (d *AutonomousDriver) steerLoop(ctx context.Context) (delivered, leaseFailed, unsent bool) {
	lease, err := d.inst.AcquireTerminalWriteLease(ctx, writelease.LeaseWriterAutonomous, d.leaseWait())
	if err != nil {
		log.Warn("AutonomousDriver: loop steer could not get write lease", "session", d.inst.Snapshot().Title, "err", err)
		return false, true, false
	}
	err = writelease.SubmitDriverContent(ctx, d.inst, lease, loopSteerText, d.paneSettlePollInterval, d.paneSettleMaxWait)
	if errors.Is(err, writelease.ErrEnterWithheld) {
		return false, false, true
	}
	if err != nil {
		log.Warn("AutonomousDriver: loop steer failed", "session", d.inst.Snapshot().Title, "err", err)
		return false, false, false
	}
	return true, false, false
}
