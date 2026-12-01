package autonomysvc

import (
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
	a.mu.Unlock()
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
	res := ReadoptionResult{Skipped: map[string]int{}}
	enabled := a.readoptionOn()
	for _, inst := range candidates {
		if inst == nil || !inst.Snapshot().Autonomous.AutonomousMode {
			continue
		}
		title := inst.Snapshot().Title
		reason, definitive := a.readoptSkipReason(inst)
		switch {
		case reason == "":
			if !enabled {
				res.Skipped["dry_run"]++
				log.Info("[Readoption] would adopt", "session", title)
				continue
			}
			if a.startForReadoption(inst) {
				res.Adopted++
				log.Info("[Readoption] adopted autonomous session", "session", title)
			} else {
				res.Skipped["start_failed"]++
			}
		case definitive && enabled:
			if err := inst.SetAutonomousStopped(domain.StopReasonCancelledShutdown); err != nil {
				log.Warn("[Readoption] could not end autonomous mode", "session", title, "reason", reason, "err", err)
				res.Skipped[reason]++
				continue
			}
			res.Cleared++
			log.Info("[Readoption] ended autonomous mode, session cannot be re-adopted", "session", title, "reason", reason)
		default:
			res.Skipped[reason]++
			log.Info("[Readoption] skipped", "session", title, "reason", reason, "enabled", enabled)
		}
	}
	return res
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
	return inst.IsBackendProcessAlive()
}

// readoptSkipReason returns why inst must not be re-adopted ("" means adopt it).
// definitive marks reasons that can never change for this session. Only sessions an
// operator or the backlog work flow drives interactively may carry autonomous mode over
// a restart: one-shot triage, review and diagnose sessions and hidden background
// sessions run once and are never revived (docs/explanation/oneshot-session-respawn-loop.md).
// A session with an initial prompt also gets the initial-prompt session driver at boot
// (bootResumeDrivers); that driver is separate from the autonomous one started here.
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
