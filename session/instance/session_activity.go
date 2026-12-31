package instance

import (
	"github.com/tstapler/stapler-squad/session/sessionevents"
	"time"
)

// touchLocked advances LastMeaningfulChangeAt monotonically. Caller must hold i.mu
// and publish the snapshot afterwards; never call the locking Touch from there.
func (i *Instance) touchLocked(_ sessionevents.SessionEventKind, at time.Time) {
	if at.After(i.LastMeaningfulChangeAt) {
		i.LastMeaningfulChangeAt = at
	}
}

// Touch advances LastMeaningfulChangeAt for callers that do not hold i.mu.
func (i *Instance) Touch(kind sessionevents.SessionEventKind, at time.Time) {
	_ = i.sendSyncErr(func(s *instanceState) error {
		s.inst.mu().Lock()
		s.inst.touchLocked(kind, at)
		snap := BuildSnapshot(s.inst)
		s.inst.snapshot().Store(snap)
		s.inst.mu().Unlock()
		return nil
	})
}
