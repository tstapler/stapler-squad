package instance

import (
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/internal/record"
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
	return !h.i.destroyed.Load() && h.i.started().Load() && !h.i.IsArchived()
}

// SessionIDChanged persists the pi session on its own goroutine, because launches run inside the
// actor and the save goes through storage. The goroutine is tracked, and Destroy joins it
// (joinPiSaves); once Destroy has begun no new save starts.
func (h piHost) SessionIDChanged() {
	save := h.i.piSaved.Load()
	if save == nil || !h.i.piSaves.begin() {
		return
	}
	go func() {
		defer h.i.piSaves.end()
		// The callback only updates an existing row, so a save racing a delete or a rename
		// cannot re-create or duplicate the session; skipping a destroyed one saves the work.
		if !h.i.destroyed.Load() {
			(*save)(h.i.piState.Data())
		}
	}()
}

// ensurePiSessionID is the ID the interactive pi is launched with. A first ID is chosen here,
// at the first pi launch, and saved at once so a restart that precedes the next full save still
// finds it. Known limit: pi looks the ID up only in the launch directory's project dir, so a
// restart that changes the directory without recreating the worktree (which forgets the ID) starts
// a fresh conversation under the old ID.
func (i *Instance) ensurePiSessionID() string {
	id, created := i.piState.EnsureSessionID()
	if created {
		piHost{i}.SessionIDChanged()
	}
	return id
}

// piSaveTracker counts in-flight pi session saves. A WaitGroup alone would let Add race Wait
// when the count is zero; begin takes the mutex that closeAndWait also takes.
type piSaveTracker struct {
	mu     sync.Mutex
	wg     sync.WaitGroup
	closed bool
}

func (t *piSaveTracker) begin() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return false
	}
	t.wg.Add(1)
	return true
}

func (t *piSaveTracker) end() { t.wg.Done() }

// closeAndWait refuses new saves, then waits at most timeout for the running ones.
func (t *piSaveTracker) closeAndWait(timeout time.Duration) {
	t.mu.Lock()
	t.closed = true
	t.mu.Unlock()
	done := make(chan struct{})
	go func() {
		t.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

func (t *piSaveTracker) reopen() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.closed = false
}

// stopPiOnArchive stops a running pi status source: an archived session is retired, and
// closing its pane does not go through StopController.
func stopPiOnArchive(s *instanceState) {
	s.inst.piState.Stop(piHost{s.inst})
}

// archiveIfNilStoppingPi is record.ArchiveAtIfNilLocked that also stops pi when it archived.
func archiveIfNilStoppingPi(s *instanceState, t time.Time) bool {
	if !record.ArchiveAtIfNilLocked(&s.inst.rec, t) {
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
	i.piSaves.closeAndWait(piSaveJoinTimeout)
}

const piSaveJoinTimeout = 5 * time.Second

func (h piHost) StatusRegistrar() pisession.Registrar {
	if manager := h.i.controllerManager.GetStatusManager(); manager != nil {
		return manager
	}
	return nil
}
