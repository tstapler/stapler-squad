package instance

import (
	"context"

	"github.com/tstapler/stapler-squad/session/shells"
)

// Shells returns the custom-shell operations of this instance.
func (i *Instance) Shells() shells.Shells {
	return i.shellState.View(shellHost{i})
}

// stopShells stops this instance's shells as part of destroying it.
func (i *Instance) stopShells() {
	i.Shells().StopAll(context.Background())
}

// shellHost feeds shells the same live fields they read when they were Instance methods
// (raw reads, not Snapshot()).
type shellHost struct{ i *Instance }

func (h shellHost) Title() string            { return h.i.Title }
func (h shellHost) Path() string             { return h.i.Path }
func (h shellHost) WorkingDir() string       { return h.i.WorkingDir }
func (h shellHost) TmuxServerSocket() string { return h.i.TmuxServerSocket }
func (h shellHost) TmuxSessionName() string  { return h.i.GetTmuxSessionName() }
