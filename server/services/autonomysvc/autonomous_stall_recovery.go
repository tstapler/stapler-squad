package autonomysvc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/notify"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/nudgeoutcomes"
	"github.com/tstapler/stapler-squad/session/writelease"
)

// stallNudgeRestartTimeout is the driver warm-up after a nudge, the value triage uses.
const stallNudgeRestartTimeout = 5 * time.Minute

// stallNudgeReserve keeps one slot of the item's nudge cap for the diagnose agent.
const stallNudgeReserve = 1

// StallNudger types the fixed stall reminder into an idle work session.
// claim must only touch storage.
type StallNudger interface {
	NudgeStalledSession(ctx context.Context, inst *instance.Instance, claim func() (bool, error)) error
}

type defaultStallNudger struct{}

func (defaultStallNudger) NudgeStalledSession(ctx context.Context, inst *instance.Instance, claim func() (bool, error)) error {
	return autonomous.NudgeStalledAutonomousSession(ctx, inst, claim)
}

// SetStallNudger replaces the nudge writer (tests).
func (a *AutonomousOrchestrationService) SetStallNudger(n StallNudger) { a.stallNudger = n }

// SetNudgeFlagReaders replaces the live readers of diagnose_nudge_enabled and
// autonomous_stall_nudge_enabled (tests; nil keeps the config-backed default).
func (a *AutonomousOrchestrationService) SetNudgeFlagReaders(diagnose, stall func() bool) {
	a.diagnoseNudgeEnabled, a.stallNudgeEnabled = diagnose, stall
}

// SetDriverRestarter replaces how a nudged session's driver is re-attached (tests).
func (a *AutonomousOrchestrationService) SetDriverRestarter(fn func(*instance.Instance, time.Duration) error) {
	a.restartDriver = fn
}

func (a *AutonomousOrchestrationService) nudger() StallNudger {
	if a.stallNudger != nil {
		return a.stallNudger
	}
	return defaultStallNudger{}
}

// nudgeFlagsOn reports both flags, each and the AND, read at this instant.
func (a *AutonomousOrchestrationService) nudgeFlagsOn() (diagnose, stall bool) {
	if a.diagnoseNudgeEnabled != nil {
		diagnose = a.diagnoseNudgeEnabled()
	} else {
		diagnose = config.EffectiveDiagnoseNudgeEnabled(config.LoadConfig())
	}
	if a.stallNudgeEnabled != nil {
		stall = a.stallNudgeEnabled()
	} else {
		stall = config.EffectiveAutonomousStallNudgeEnabled(config.LoadConfig())
	}
	return diagnose, stall
}

// beginRecovery returns a ctx that stopAndDeregisterDriver (user stop, delete, pause or
// toggle-off) cancels, so an in-flight nudge never outlives a requested stop.
func (a *AutonomousOrchestrationService) beginRecovery(title string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(a.DriverContext())
	self := &stallRecovery{cancel: cancel}
	a.mu.Lock()
	a.installRecoveryLocked(title, self)
	a.mu.Unlock()
	return ctx, a.releaseRecovery(title, self)
}

// tryBeginRecovery is beginRecovery that refuses (ok=false) when a recovery is already
// live for title, checking and registering under one lock hold.
func (a *AutonomousOrchestrationService) tryBeginRecovery(title string) (ctx context.Context, release func(), ok bool) {
	ctx, cancel := context.WithCancel(a.DriverContext())
	self := &stallRecovery{cancel: cancel}
	a.mu.Lock()
	if _, live := a.recoveries[title]; live {
		a.mu.Unlock()
		cancel()
		return nil, nil, false
	}
	a.installRecoveryLocked(title, self)
	a.mu.Unlock()
	return ctx, a.releaseRecovery(title, self), true
}

func (a *AutonomousOrchestrationService) installRecoveryLocked(title string, r *stallRecovery) {
	if a.recoveries == nil {
		a.recoveries = make(map[string]*stallRecovery)
	}
	a.recoveries[title] = r
}

func (a *AutonomousOrchestrationService) releaseRecovery(title string, self *stallRecovery) func() {
	return func() {
		a.mu.Lock()
		if a.recoveries[title] == self { // a newer recovery may own the slot
			delete(a.recoveries, title)
		}
		a.mu.Unlock()
		self.cancel()
	}
}

// stallRecovery's pointer identity is the token a release checks before deleting.
type stallRecovery struct{ cancel context.CancelFunc }

func (a *AutonomousOrchestrationService) cancelRecovery(title string) {
	a.mu.Lock()
	r := a.recoveries[title]
	a.mu.Unlock()
	if r != nil {
		r.cancel()
	}
}

// canRestart is the last check before touching a pane or starting a driver: the
// session is still live, unarchived, not retrying, autonomy was not turned off,
// and no stop was requested.
func canRestart(ctx context.Context, inst *instance.Instance) bool {
	if ctx.Err() != nil {
		return false
	}
	snap := inst.Snapshot()
	return snap.Status == domain.Active && snap.ArchivedAt == nil && snap.Autonomous.AutonomousMode && !inst.IsRetryPending()
}

// reattachDriver starts a fresh driver on inst unless one is already registered.
func (a *AutonomousOrchestrationService) reattachDriver(inst *instance.Instance, timeout time.Duration) error {
	if a.restartDriver != nil {
		return a.restartDriver(inst, timeout)
	}
	a.mu.Lock()
	_, present := a.drivers[inst.Snapshot().Title]
	a.mu.Unlock()
	if present {
		return nil
	}
	return a.startDriver(inst, timeout)
}

var errNotRestartable = errors.New("session is no longer restartable")

// planStall evaluates the ADR-001 decision table. wouldNudge is the plan with
// both flags forced on, so a disabled nudge is recorded as such.
func (a *AutonomousOrchestrationService) planStall(ctx context.Context, storage *session.Storage, inst *instance.Instance, item *backlogdto.BacklogItemData, rec stopRecord) (plan domain.StallAction, wouldNudge bool, none noneCause) {
	diagnoseOn, stallOn := a.nudgeFlagsOn()
	in := domain.StallDecisionInput{
		Reason:           rec.reason(),
		State:            rec.State,
		NudgeEnabled:     diagnoseOn && stallOn,
		ItemInWorkStatus: domain.BacklogStatus(item.Status) == domain.BacklogStatusInProgress,
		Archived:         inst.IsArchived(),
		RetryPending:     inst.IsRetryPending(),
		DialogPending:    errors.Is(inst.CheckFreeformWrite(), writelease.ErrDialogPending),
	}
	// Fail closed: an unreadable allowance is "not allowed"; the claim is authoritative.
	allowed, _, err := storage.DiagnoseNudgeAllowedWithReserve(ctx, item.ID, domain.StuckReasonAutonomousStuck, stallNudgeReserve)
	in.NudgeAllowed = err == nil && allowed
	plan = domain.DecideStallAction(in)
	recordStallCapSkip(in, inst.Snapshot().Title)
	in.NudgeEnabled = true
	wouldNudge = domain.DecideStallAction(in) == domain.StallActionNudge
	switch {
	case in.Archived:
		none = noneCauseArchived
	case in.RetryPending:
		none = noneCauseRetryPending
	case in.DialogPending:
		none = noneCauseDialogPending
	}
	return plan, wouldNudge, none
}

// recordStallCapSkip counts a stall whose only obstacle to a nudge was the cap.
func recordStallCapSkip(in domain.StallDecisionInput, title string) {
	if !in.NudgeEnabled || in.NudgeAllowed {
		return
	}
	in.NudgeAllowed = true
	if domain.DecideStallAction(in) == domain.StallActionNudge {
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindStall, nudgeoutcomes.NudgeOutcomeSkippedCap, title)
	}
}

// nudgeOutcomeLabel maps the stop-row outcome to the durable counter's
// vocabulary; ok is false for outcomes that are not attempts.
func nudgeOutcomeLabel(o nudgeOutcome) (label nudgeoutcomes.NudgeOutcomeLabel, ok bool) {
	switch o {
	case nudgeOutcomeSuccess:
		return nudgeoutcomes.NudgeOutcomeDelivered, true
	case nudgeOutcomeUncertain:
		return nudgeoutcomes.NudgeOutcomeUncertain, true
	case nudgeOutcomeCtxCancelled, nudgeOutcomeNotRestartable:
		return nudgeoutcomes.NudgeOutcomeCancelled, true
	case nudgeOutcomeSlotUnavailable:
		return nudgeoutcomes.NudgeOutcomeSkippedCap, true
	case nudgeOutcomeNotIdle:
		return nudgeoutcomes.NudgeOutcomeNotIdle, true
	case nudgeOutcomeLeaseBusy:
		return nudgeoutcomes.NudgeOutcomeLeaseBusy, true
	case nudgeOutcomeOwnership:
		return nudgeoutcomes.NudgeOutcomeOwnership, true
	case nudgeOutcomeRestartFailed:
		return nudgeoutcomes.NudgeOutcomeRestartFailed, true
	}
	return "", false
}

func recordStallNudgeOutcome(title string, o nudgeOutcome) {
	if label, ok := nudgeOutcomeLabel(o); ok {
		nudgeoutcomes.RecordNudgeOutcome(nudgeoutcomes.NudgeKindStall, label, title)
	}
}

// classifyNudgeError maps the writer's error to the outcome class and whether
// the pane may be left alone (no fallback respawn). Uncertain delivery is
// checked before ctx errors: its wrapped cause may itself be a ctx error.
func classifyNudgeError(err error) (outcome nudgeOutcome, leavePane bool) {
	switch {
	case err == nil:
		return nudgeOutcomeSuccess, false
	case errors.Is(err, domain.ErrNudgeSubmitUncertain):
		return nudgeOutcomeUncertain, true
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return nudgeOutcomeCtxCancelled, true
	case errors.Is(err, errNotRestartable), errors.Is(err, autonomous.ErrNudgeSessionNotActive):
		return nudgeOutcomeNotRestartable, true
	case errors.Is(err, autonomous.ErrNudgeClaimFailed):
		return nudgeOutcomeSlotUnavailable, false
	case errors.Is(err, autonomous.ErrNudgeTargetNotIdle):
		return nudgeOutcomeNotIdle, false
	case errors.Is(err, writelease.ErrDialogPending): // before ErrLeaseBusy, which it matches
		return nudgeOutcomeLeaseBusy, true
	case errors.Is(err, writelease.ErrLeaseBusy):
		return nudgeOutcomeLeaseBusy, false
	case errors.Is(err, autonomous.ErrNudgeSlotUnavailable):
		return nudgeOutcomeSlotUnavailable, false
	default:
		return nudgeOutcomeOwnership, false
	}
}

// nudgeStalledWorkSession runs the nudge plan end to end and returns the action
// the stop finally took; rec.Recovery carries the outcome for the row and copy.
// A false return from the fallback means the caller must run the respawn body.
func (a *AutonomousOrchestrationService) nudgeStalledWorkSession(ctx, rctx context.Context, storage *session.Storage, inst *instance.Instance, item *backlogdto.BacklogItemData, rec *stopRecord) (respawn, detached bool) {
	nudgeCap := config.LoadConfig().DiagnoseNudgeMaxAttemptsOrDefault() - stallNudgeReserve
	rec.Recovery.NudgeCap = nudgeCap
	// The claim uses the outer ctx on purpose: the writer checks rctx right before it.
	claim := func() (bool, error) {
		// A flag flipped off since planning must not still type into the pane.
		if diagnoseOn, stallOn := a.nudgeFlagsOn(); !diagnoseOn || !stallOn {
			return false, nil
		}
		r, err := storage.ClaimDiagnoseNudgeSlot(ctx, item.ID, domain.StuckReasonAutonomousStuck, stallNudgeReserve)
		return r.Claimed, err
	}

	title := inst.Snapshot().Title
	var err error
	if !canRestart(rctx, inst) {
		err = rctx.Err()
		if err == nil {
			err = errNotRestartable
		}
	} else {
		err = a.nudger().NudgeStalledSession(rctx, inst, claim)
	}
	outcome, leave := classifyNudgeError(err)
	recordStallNudgeOutcome(title, outcome)
	if err != nil {
		log.Warn("[AutonomousDriver] stall nudge not delivered", "session", title, "item", item.ID, "nudge_outcome", string(outcome), "err", err)
	}
	switch {
	case outcome == nudgeOutcomeSuccess:
		if n, cErr := storage.DiagnoseNudgeCount(ctx, item.ID, domain.StuckReasonAutonomousStuck); cErr == nil {
			rec.Recovery.NudgeUsed = n
		}
		if !canRestart(rctx, inst) {
			// The pane was nudged; a stop landed before re-attach (the nudged agent's
			// own request_review does this). Report the delivery, attach nothing.
			rec.Recovery.NudgeOutcome = nudgeOutcomeSuccess
			rec.Recovery.Action = stopActionNudged
			return false, true
		}
		if rErr := a.reattachDriver(inst, stallNudgeRestartTimeout); rErr != nil {
			log.Warn("[AutonomousDriver] driver re-attach after nudge failed", "session", title, "err", rErr)
			rec.Recovery.NudgeOutcome = nudgeOutcomeRestartFailed
			recordStallNudgeOutcome(title, nudgeOutcomeRestartFailed)
			return true, false
		}
		if !canRestart(rctx, inst) {
			// A stop landed between the check and registration; drop the new driver.
			a.deregisterDriver(title)
			rec.Recovery.NudgeOutcome = nudgeOutcomeSuccess
			rec.Recovery.Action = stopActionNudged
			return false, true
		}
		_ = inst.ClearAutonomousStopReason() // the run is live again
		rec.Recovery.NudgeOutcome = nudgeOutcomeSuccess
		rec.Recovery.Action = stopActionNudged
		return false, false
	case leave:
		rec.Recovery.NudgeOutcome = outcome
		rec.Recovery.Action = stopActionNone
		return false, false
	default:
		rec.Recovery.NudgeOutcome = outcome
		return true, false
	}
}

// refreshStuckRow rewrites the open row's context with the final recovery;
// best effort, the outcome is already decided.
func (a *AutonomousOrchestrationService) refreshStuckRow(ctx context.Context, storage *session.Storage, item *backlogdto.BacklogItemData, rec stopRecord) {
	if _, err := storage.MarkStuck(ctx, item.ID, domain.StuckReasonAutonomousStuck, domain.BacklogStatus(item.Status), formatStopDetail(rec)); err != nil {
		log.Warn("[AutonomousDriver] refresh autonomous_stuck row failed", "item", item.ID, "err", err)
	}
}

// publishNudged tells the operator, at INFO, that no action is needed.
func (a *AutonomousOrchestrationService) publishNudged(sessionUUID, title, itemID string, rec stopRecord) {
	a.bus.Publish(events.NewNotificationEvent(
		sessionUUID, title, "autonomous-nudged-"+sessionUUID,
		int32(10), // NotificationType_INFO
		notify.DerivePriority(false, false),
		stopTitle(rec.Recovery),
		fmt.Sprintf("Session '%s': %s", title, plainSummary(rec.reason(), rec.State, rec.Recovery)),
		events.SessionScopedMetadata(nil, itemID),
	))
}

// stallStuckReason is the durable stuck reason for a stalled run: a driver that
// parked itself on a repeated-action loop gets its own reason, every other stall
// stays autonomous_stuck.
func stallStuckReason(outcome autonomous.AutonomousDriverOutcome) domain.StuckReason {
	if outcome.NormalizedStopReason() == domain.StopReasonLoopDetected {
		return domain.StuckReasonRepeatedLoop
	}
	return domain.StuckReasonAutonomousStuck
}

// parkLoopingSession records the repeated_action_loop row and leaves the session
// alone: no nudge and no respawn, since either would resume the loop the driver
// just gave up on. The operator is notified through the stuck row.
func (a *AutonomousOrchestrationService) parkLoopingSession(ctx context.Context, storage *session.Storage, item *backlogdto.BacklogItemData, rec *stopRecord, applyStop func(domain.StallAction)) stallResult {
	rec.Recovery = stopRecovery{Action: stopActionNone}
	if _, err := storage.MarkStuck(ctx, item.ID, domain.StuckReasonRepeatedLoop, domain.BacklogStatus(item.Status), formatStopDetail(*rec)); err != nil {
		log.Warn("[AutonomousDriver] MarkStuck(repeated_action_loop) failed", "item", item.ID, "err", err)
	} else if _, err := storage.MarkStuckNotified(ctx, item.ID, domain.StuckReasonRepeatedLoop); err != nil {
		log.Warn("[AutonomousDriver] MarkStuckNotified(repeated_action_loop) failed", "item", item.ID, "err", err)
	}
	applyStop(domain.StallActionNone)
	return stallResult{Action: domain.StallActionNone}
}
