package instance

import (
	"context"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/shells"
)

// defaultShellStopTimeout leaves most of destroyChainTimeout for killing the agent and removing
// the worktree.
const defaultShellStopTimeout = 2 * time.Second

// Shells returns the custom-shell operations of this instance.
func (i *Instance) Shells() shells.Shells {
	return i.shellState.View(shellHost{i})
}

// StopShells stops this instance's shells as part of removing it, waiting a bounded time. Run it
// before the session's row is deleted: the persisted shells are found through that row.
func (i *Instance) StopShells() {
	timeout := i.shellStopTimeout
	if timeout <= 0 {
		timeout = defaultShellStopTimeout
	}
	i.StopShellsWithin(timeout)
}

// StopShellsWithin is StopShells with the caller's own bound, for a request that must not wait on
// a slow shell: the stop keeps going in the background, and the persisted shells are read first.
func (i *Instance) StopShellsWithin(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		i.Shells().StopAll(context.Background())
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		log.Warn("timed out stopping shells; they keep stopping in the background", "session", i.Snapshot().Title)
	}
}

// shellHost feeds shells this instance's current fields, read from the published snapshot.
type shellHost struct{ i *Instance }

func (h shellHost) Title() string            { return h.i.Snapshot().Title }
func (h shellHost) SessionUUID() string      { return h.i.Snapshot().UUID }
func (h shellHost) Path() string             { return h.i.Snapshot().Path }
func (h shellHost) WorkingDir() string       { return h.i.Snapshot().WorkingDir }
func (h shellHost) TmuxServerSocket() string { return h.i.Snapshot().TmuxServerSocket }
func (h shellHost) TmuxSessionName() string  { return h.i.GetTmuxSessionName() }
