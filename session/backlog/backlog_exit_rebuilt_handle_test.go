package backlog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// attachControlMode stops the controller (the PTY EOF reporter) and attaches control mode,
// leaving it as the only witness of an exit.
func (f *tmuxExit) attachControlMode(t *testing.T) {
	t.Helper()
	f.inst.StopController()
	require.NoError(t, f.inst.Terminal().StartControlMode())
	require.NoError(t, wait.WaitForCondition(func() bool {
		out, err := safeexec.CommandContext(context.Background(), tmux.Binary(), "-L", f.socket, "list-clients", "-F", "#{client_control_mode}").Output()
		return err == nil && strings.Contains(string(out), "1")
	}, wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "control client attached"}))
}

// requireControlModeReport kills the tmux session from outside and waits for control mode to
// report it.
func (f *tmuxExit) requireControlModeReport(t *testing.T) {
	t.Helper()
	f.attachControlMode(t)

	f.killFromOutside(t)

	f.waitRow(t, "row ended", ended)
	require.Len(t, f.exits.seen(), 1)
}

// Our control client can be detached while the program keeps running.
func TestRealTmux_should_StayActive_When_OnlyTheControlClientIsDetached(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	f.attachControlMode(t)

	require.NoError(t, safeexec.CommandContext(context.Background(), tmux.Binary(), "-L", f.socket, "detach-client", "-s", f.sessionName(t)).Run())

	assert.Never(t, func() bool { return len(f.exits.seen()) > 0 }, 2*time.Second, 20*time.Millisecond)
	assert.Equal(t, domain.Active, f.inst.GetLifecycleStatus())

	// The ignored detach must not use up the report of the exit that follows.
	require.NoError(t, f.inst.Terminal().StopControlMode())
	f.requireControlModeReport(t)
}

func TestRealTmux_should_ReportAControlModeExit_When_SessionIsNew(t *testing.T) {
	t.Parallel()
	newTmuxExit(t).requireControlModeReport(t)
}

// The restart builds a new tmux handle, which needs its own exit callback.
func TestRealTmux_should_ReportAControlModeExit_When_RestartRebuiltTheHandle(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	_, err := f.inst.SwitchWorkspace(instance.WorkspaceSwitchRequest{Type: instance.SwitchTypeRevision, Target: "unused"})
	require.NoError(t, err)

	f.requireControlModeReport(t)
}

// Opening the terminal of a killed session restores it on a handle that can hold a PTY.
func TestRealTmux_should_AttachAPTY_When_RestoringAKilledSession(t *testing.T) {
	t.Parallel()
	f := newTmuxExit(t)
	require.NoError(t, f.inst.KillSession())

	require.NoError(t, f.inst.RestoreProcess(f.inst.ActiveDir()))

	_, err := f.inst.Terminal().RestoredPTY()
	require.NoError(t, err)
}
