package instance

import (
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/pisession"
)

// PiConversation is what other packages may do with a session's pi data. The status
// subprocess and restart suppression stay with the instance.
type PiConversation interface {
	SessionID() string
	WithSession(fn func(*domain.PiSessionData))
}

// Pi returns the pi conversation data of this instance.
func (i *Instance) Pi() PiConversation {
	return piView{&i.piState}
}

// piView hides the rest of pisession.State, so a type assertion cannot recover it.
type piView struct{ state *pisession.State }

func (v piView) SessionID() string                          { return v.state.SessionID() }
func (v piView) WithSession(fn func(*domain.PiSessionData)) { v.state.WithSession(fn) }

// piController adapts the pi component to programExtension, so StartController and
// StopController dispatch to it instead of growing an if-branch. pi has no PTY output
// for the claude controller to scrape, so the two are mutually exclusive per instance.
type piController struct{ pi *pisession.State }

var _ programExtension = piController{}

func (c piController) Supported(i *Instance) bool { return c.pi.Supported(i.Program) }

func (c piController) Running() bool { return c.pi.Running() }

func (c piController) StartController(i *Instance) error { return c.pi.Start(piHost{i}) }

func (c piController) StopController(i *Instance) { c.pi.Stop(piHost{i}) }

// piHost feeds pisession this instance's current fields.
type piHost struct{ i *Instance }

func (h piHost) Title() string   { return h.i.Snapshot().Title }
func (h piHost) Program() string { return h.i.Snapshot().Program }
func (h piHost) Path() string    { return h.i.Snapshot().Path }

func (h piHost) MayRun() bool {
	return !h.i.destroyed.Load() && h.i.started.Load() && !h.i.IsArchived()
}

// SessionIDChanged persists the resumable pi session on its own goroutine: the caller is the
// reader that Stop joins, and Stop may be called from the actor. The goroutine is tracked, and
// Destroy joins it (joinPiSaves).
func (h piHost) SessionIDChanged() {
	save := h.i.piSaved.Load()
	if save == nil {
		return
	}
	h.i.piSaves.Add(1)
	go func() {
		defer h.i.piSaves.Done()
		// The callback only updates an existing row, so a save racing a delete or a rename
		// cannot re-create or duplicate the session; skipping a destroyed one saves the work.
		if !h.i.destroyed.Load() {
			(*save)(h.i.piState.PersistableData())
		}
	}()
}

// stopPiOnArchive stops a running pi status source: an archived session is retired, and
// closing its pane does not go through StopController.
func stopPiOnArchive(s *instanceState) {
	s.inst.piState.Stop(piHost{s.inst})
}

// archiveIfNilStoppingPi is archiveAtIfNilLocked that also stops pi when it archived.
func archiveIfNilStoppingPi(s *instanceState, t time.Time) bool {
	if !archiveAtIfNilLocked(s, t) {
		return false
	}
	stopPiOnArchive(s)
	return true
}

// SetPiSessionSavedCallback registers the writer for a pi session that pi can resume. It must
// update the session's existing row (keyed by UUID) and never create one.
func (i *Instance) SetPiSessionSavedCallback(save func(domain.PiSessionData)) {
	if save == nil {
		i.piSaved.Store(nil)
		return
	}
	i.piSaved.Store(&save)
}

// joinPiSaves waits, with a bound, for in-flight pi session saves, so Destroy returns after
// them and a delete that follows cannot be overtaken by one.
func (i *Instance) joinPiSaves() {
	done := make(chan struct{})
	go func() {
		i.piSaves.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(piSaveJoinTimeout):
	}
}

const piSaveJoinTimeout = 5 * time.Second

func (h piHost) StatusRegistrar() pisession.Registrar {
	if manager := h.i.controllerManager.GetStatusManager(); manager != nil {
		return manager
	}
	return nil
}
