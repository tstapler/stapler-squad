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

// StopShells stops this instance's shells as part of destroying it, waiting a bounded time for
// both the listing of the persisted shells and the stop. Run it before the session's row is
// deleted: the persisted shells are found through that row.
func (i *Instance) StopShells() {
	timeout := i.shellStopTimeout
	if timeout <= 0 {
		timeout = defaultShellStopTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	i.stopShells(ctx, timeout)
}

// StopShellsWithin is for a delete request: the persisted shells are listed first, waiting as long
// as that takes (the caller removes the session's row as soon as this returns, and they are found
// through it), and only the stop itself is bounded; it keeps going in the background.
func (i *Instance) StopShellsWithin(timeout time.Duration) {
	i.stopShells(context.Background(), timeout)
}

func (i *Instance) stopShells(listCtx context.Context, timeout time.Duration) {
	i.Shells().PrepareStop(listCtx)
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
func (h shellHost) ActiveDir() string        { return h.i.Workspace().ActiveDir }
func (h shellHost) WorkingDir() string       { return h.i.Snapshot().WorkingDir }
func (h shellHost) TmuxServerSocket() string { return h.i.Snapshot().TmuxServerSocket }
func (h shellHost) TmuxSessionName() string  { return h.i.GetTmuxSessionName() }
