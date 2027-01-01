package autonomysvc

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

// ReadoptionResult counts what one boot re-adoption pass did.
type ReadoptionResult struct {
	Adopted int
	// Cleared counts sessions whose persisted autonomous mode was ended because they
	// can never be re-adopted (archived, one-shot or not live).
	Cleared int
	// Skipped counts candidates left alone, by reason.
	Skipped map[string]int
}

// SetReadoptionGate wires an extra admission check, evaluated per candidate (the
// account-wide quota pause). allow=false defers the session with the given reason.
func (a *AutonomousOrchestrationService) SetReadoptionGate(fn func() (allow bool, reason string)) {
	a.mu.Lock()
	a.readoptionGate = fn
	if a.gateWired == nil {
		a.gateWired = make(chan struct{})
	}
	if !a.gateWiredClosed {
		a.gateWiredClosed = true
		close(a.gateWired)
	}
	a.mu.Unlock()
}

// SetReadoptionFallback wires fn, called once for every candidate a re-adoption pass leaves
// without an autonomous driver for good, so its caller can drive the session another way. It is
// not called while the readoption gate denies or is unwired: nothing may prompt a session then,
// and nothing calls it again on resume. Set it before the pass runs.
func (a *AutonomousOrchestrationService) SetReadoptionFallback(fn func(*instance.Instance)) {
	a.readoptFallback = fn
}

// WaitReadoptionGate blocks until SetReadoptionGate has run, or timeout/ctx ends, and
// reports whether the gate is wired. The boot goroutine starts before all wiring is done;
// re-adopting without the quota gate would bypass it.
func (a *AutonomousOrchestrationService) WaitReadoptionGate(ctx context.Context, timeout time.Duration) bool {
	a.mu.Lock()
	if a.gateWired == nil {
		a.gateWired = make(chan struct{})
	}
	wired := a.gateWired
	a.mu.Unlock()
	select {
	case <-wired:
		return ctx.Err() == nil
	case <-ctx.Done():
		return false
	case <-time.After(timeout):
		return false
	}
}

// sleepUnlessDone waits d and reports whether ctx is still live afterwards. When the timer
// and the cancellation are both ready, select picks either, so the context is checked again.
func sleepUnlessDone(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return ctx.Err() == nil
	}
}

// readoptRetryDelay is how long a not-live candidate gets to come up before its mode is ended.
const readoptRetryDelay = 60 * time.Second

// ReadoptDriversWithRetry is the production entry point. A session that is not live at boot
// may only be slow to start, so its mode is kept and it is checked once more after
// readoptRetryDelay (ctx cancels that check); only then is a still-not-live session ended.
func (a *AutonomousOrchestrationService) ReadoptDriversWithRetry(ctx context.Context, candidates []*instance.Instance) ReadoptionResult {
	res, retry := a.readopt(candidates, false)
	if len(retry) == 0 {
		return res
	}
	delay := a.readoptRetryAfter
	if delay <= 0 {
		delay = readoptRetryDelay
	}
	go func() {
		if !sleepUnlessDone(ctx, delay) {
			return // shutting down: never start drivers on a stopping server
		}
		final, _ := a.readopt(retry, true)
		log.Info("[Readoption] retry pass finished", "adopted", final.Adopted, "cleared", final.Cleared, "skipped", final.Skipped)
	}()
	return res
}

// ReadoptDrivers is the boot half of autonomous_driver_readoption. A shutdown stop keeps
// AutonomousMode on when the flag is set; this pass starts a driver for each such session
// that is still live, and ends the mode of the ones that never can be re-adopted, so no
// session is left in autonomous mode without a driver.
//
// It must run after the boot-init goroutine has started instances and reconciled live
// panes (server.startInstanceBootInit does, as its last step): before that, a session that
// is about to become live still reports Started()==false and would lose its mode.
//
// With the flag off it only logs what it would do (a dry run). It is idempotent: a session
// that already has a driver is skipped, and an archived session is never revived.
func (a *AutonomousOrchestrationService) ReadoptDrivers(candidates []*instance.Instance) ReadoptionResult {
	res, _ := a.readopt(candidates, true)
	return res
}

// readopt runs one pass. With final=false a not-live session keeps its mode and is returned
// for a later pass instead of being ended.
func (a *AutonomousOrchestrationService) readopt(candidates []*instance.Instance, final bool) (ReadoptionResult, []*instance.Instance) {
	res := ReadoptionResult{Skipped: map[string]int{}}
	var retry []*instance.Instance
	enabled := a.readoptionOn()
	for _, inst := range candidates {
		if inst == nil {
			continue
		}
		switch a.readoptOne(inst, enabled, final, &res) {
		case readoptRetry:
			retry = append(retry, inst)
		case readoptUndriven:
			a.runFallback(inst)
		case readoptDriven:
		}
	}
	return res, retry
}

func (a *AutonomousOrchestrationService) runFallback(inst *instance.Instance) {
	if a.readoptFallback == nil {
		return
	}
	a.mu.Lock()
	gate := a.readoptionGate
	a.mu.Unlock()
	if gate != nil {
		if allow, _ := gate(); allow {
			a.readoptFallback(inst)
			return
		}
	}
	log.Debug("[Readoption] gate denies; not prompting", "session", inst.Snapshot().Title)
}

// readoptOutcome is what one pass left a candidate with.
type readoptOutcome int

const (
	readoptDriven   readoptOutcome = iota // an autonomous driver is registered
	readoptUndriven                       // no autonomous driver, and none coming
	readoptRetry                          // not live yet; a later pass decides
)

// readoptOne adopts, ends or skips one candidate and counts it in res.
func (a *AutonomousOrchestrationService) readoptOne(inst *instance.Instance, enabled, final bool, res *ReadoptionResult) readoptOutcome {
	if !inst.Snapshot().Autonomous.AutonomousMode {
		return readoptUndriven
	}
	title := inst.Snapshot().Title
	reason, definitive := a.readoptSkipReason(inst)
	switch {
	case reason == "":
		if !enabled {
			res.Skipped["dry_run"]++
			log.Info("[Readoption] would adopt", "session", title)
			return readoptUndriven
		}
		if !a.startForReadoption(inst) {
			res.Skipped["start_failed"]++
			return readoptUndriven
		}
		res.Adopted++
		log.Info("[Readoption] adopted autonomous session", "session", title)
		return readoptDriven
	case reason == "not_live" && !final && enabled:
		res.Skipped["not_live_retry"]++
		log.Info("[Readoption] not live yet; will check again", "session", title)
		return readoptRetry
	case definitive && enabled:
		if err := inst.SetAutonomousStopped(domain.StopReasonCancelledShutdown); err != nil {
			log.Warn("[Readoption] could not end autonomous mode", "session", title, "reason", reason, "err", err)
			res.Skipped[reason]++
			return readoptUndriven
		}
		res.Cleared++
		log.Info("[Readoption] ended autonomous mode, session cannot be re-adopted", "session", title, "reason", reason)
		return readoptUndriven
	default:
		res.Skipped[reason]++
		log.Info("[Readoption] skipped", "session", title, "reason", reason, "enabled", enabled)
		if reason == "already_running" {
			return readoptDriven
		}
		return readoptUndriven
	}
}

// startForReadoption starts a driver and reports whether one is now registered.
func (a *AutonomousOrchestrationService) startForReadoption(inst *instance.Instance) bool {
	if a.readoptStart != nil {
		return a.readoptStart(inst)
	}
	a.StartAutonomousDriverForInstance(inst)
	_, ok := a.DriverRunID(inst.Snapshot().Title)
	return ok
}

// paneAlive reports whether inst's backend process is really running, not just
// that its record says Active. Tests replace it.
func (a *AutonomousOrchestrationService) paneAlive(inst *instance.Instance) bool {
	if a.readoptLive != nil {
		return a.readoptLive(inst)
	}
	return inst.Terminal().IsBackendProcessAlive()
}

// readoptSkipReason returns why inst must not be re-adopted ("" means adopt it).
// definitive marks reasons that can never change for this session. Only sessions an
// operator or the backlog work flow drives interactively may carry autonomous mode over
// a restart: one-shot triage, review and diagnose sessions and hidden background
// sessions run once and are never revived (docs/explanation/oneshot-session-respawn-loop.md).
// A session with an initial prompt also gets the initial-prompt session driver at boot
// (bootResumeDrivers); that driver is separate from the autonomous one started here. A cold-restored
// session's continuation driver is not: see SetReadoptionFallback.
func (a *AutonomousOrchestrationService) readoptSkipReason(inst *instance.Instance) (reason string, definitive bool) {
	if inst.IsArchived() {
		return "archived", true
	}
	snap := inst.Snapshot()
	if snap.OneShot || snap.Hidden || instance.IsOneShot(inst) {
		return "one_shot", true
	}
	if !inst.Started() || inst.Paused() || inst.IsHibernated() || !inst.IsActive() || !a.paneAlive(inst) {
		return "not_live", true
	}
	if _, running := a.DriverRunID(snap.Title); running {
		return "already_running", false
	}
	if a.pool == nil && a.readoptStart == nil {
		return "no_pool", false
	}
	a.mu.Lock()
	gate := a.readoptionGate
	a.mu.Unlock()
	if gate != nil {
		if allow, why := gate(); !allow {
			return "gate_" + why, false
		}
	}
	return "", false
}
