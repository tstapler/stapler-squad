package instance

import (
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// unkillablePM has a session whose Close fails while its PTY stays readable.
type unkillablePM struct{ pipePM }

func (unkillablePM) HasSession() bool { return true }
func (unkillablePM) Close() error     { return errors.New("kill-session failed") }

func TestKillSession_should_KeepAController_When_CloseFails(t *testing.T) {
	t.Parallel()
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	inst := NewWithData(fields.Data{Title: "unkillable", Program: "claude", Status: domain.Active})
	inst.SetProcessManagerForTest(unkillablePM{pipePM{pty: reader}})
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	inst.started().Store(true)
	require.NoError(t, inst.StartController())
	t.Cleanup(inst.StopController)

	require.Error(t, inst.KillSession())

	assert.NotNil(t, inst.GetController(), "the session survived the failed kill, so it must still be watched")
}

// switchablePM is a pane a workspace switch can kill and cold start without tmux.
type switchablePM struct{ noopProcessManager }

func (switchablePM) HasSession() bool { return true }

// Not parallel: the pi-support flag is process-global.
func TestSwitchWorkspace_should_RestartThePiSource_When_ItRestartsThePane(t *testing.T) {
	inst, _ := startablePiInstance(t, "pi-switch")
	inst.SessionType = domain.SessionTypeDirectory
	inst.Path = t.TempDir()
	inst.loadStatus(domain.Active)
	inst.snapshot().Store(BuildSnapshot(inst))
	inst.SetProcessManagerForTest(switchablePM{})
	require.NoError(t, inst.StartController())
	require.True(t, inst.piState.Running())

	_, err := inst.SwitchWorkspace(WorkspaceSwitchRequest{Type: SwitchTypeRevision, Target: "unused"})

	require.NoError(t, err)
	assert.True(t, inst.piState.Running())
}
