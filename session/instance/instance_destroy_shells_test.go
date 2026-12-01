package instance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/shells"
)

func TestDestroy_should_StopTheSessionsShells(t *testing.T) {
	t.Parallel()
	for name, started := range map[string]bool{"started": true, "never started": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := &Instance{Title: "destroy-shells"}
			inst.started.Store(started)
			inst.Shells().AddShellInMemory(&shells.Shell{ID: "a", Status: shells.ShellStatusRunning})
			// AddShellInMemory stores the shell as given, with no tmux handle to close.

			require.NoError(t, inst.Destroy())

			got := inst.Shells().ListShellsInMemory()
			require.Len(t, got, 1)
			assert.Equal(t, shells.ShellStatusStopped, got[0].Status)
		})
	}
}
