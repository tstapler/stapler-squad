package instance

import "github.com/tstapler/stapler-squad/session/shells"

// Shells returns the custom-shell operations of this instance.
func (i *Instance) Shells() shells.Shells {
	return i.shellState.View(shellHost{i})
}

// shellHost feeds shells the same live fields they read when they were Instance methods
// (raw reads, not Snapshot()).
type shellHost struct{ i *Instance }

func (h shellHost) Title() string            { return h.i.Title }
func (h shellHost) ActiveDir() string        { return h.i.Workspace().ActiveDir }
func (h shellHost) WorkingDir() string       { return h.i.WorkingDir }
func (h shellHost) TmuxServerSocket() string { return h.i.TmuxServerSocket }
func (h shellHost) TmuxSessionName() string  { return h.i.GetTmuxSessionName() }
