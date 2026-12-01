package instance

import (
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

// SessionIDChanged saves on its own goroutine: the caller is the reader that Stop joins, and
// the save goes through the actor, which may be the one calling Stop.
func (h piHost) SessionIDChanged() {
	h.i.claudeSessionMu.RLock()
	save := h.i.claudeSessionIDSavedCallback
	h.i.claudeSessionMu.RUnlock()
	if save == nil {
		return
	}
	go func() {
		// Saving a destroyed session could re-create its deleted row.
		if !h.i.destroyed.Load() {
			save()
		}
	}()
}

func (h piHost) StatusRegistrar() pisession.Registrar {
	if manager := h.i.controllerManager.GetStatusManager(); manager != nil {
		return manager
	}
	return nil
}
