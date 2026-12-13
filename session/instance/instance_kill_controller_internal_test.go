package instance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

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
