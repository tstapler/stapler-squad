package autonomous

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/testutil"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// The checker tests archival and suspension once, before it respawns a dead pane. A user
// action landing after that check must not be undone on the running instance.
func TestHealthRecovery_should_NotLeaveTheLiveInstanceActive_When_ItIsRetiredMidRecovery(t *testing.T) {
	t.Parallel()
	actions := map[string]func(*instance.Instance) error{
		"archive": func(i *instance.Instance) error {
			i.SetArchivedAtIfNilAndStop(time.Now())
			return i.KillSession()
		},
		"stop":      (*instance.Instance).StopByUser,
		"pause":     (*instance.Instance).Pause,
		"hibernate": func(i *instance.Instance) error { return i.Hibernate(context.Background()) },
	}
	for name, retire := range actions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if testing.Short() {
				t.Skip("starts real tmux sessions")
			}
			socket := testutil.CreateIsolatedTmuxServer(t).GetSocketName()
			require.NotEmpty(t, socket)
			dir := t.TempDir()
			script := filepath.Join(dir, "program.sh")
			require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nwhile [ ! -s \"$1\" ]; do sleep 0.05; done\nexit \"$(cat \"$1\")\"\n"), 0o755))
			release := filepath.Join(dir, "release")
			live, err := instance.NewInstance(instance.InstanceOptions{
				Title: "retire-" + uuid.NewString()[:8], Path: dir, Program: script + " " + release,
				SessionType: domain.SessionTypeDirectory, TmuxPrefix: "test_retire_", TmuxServerSocket: socket,
			})
			require.NoError(t, err)
			require.NoError(t, live.Start(true))
			t.Cleanup(func() { _ = live.Destroy() })
			live.SetStatusManager(statusmgr.NewInstanceStatusManager())
			require.NoError(t, live.StartController())

			retired := false
			checker := NewSessionHealthChecker(nil, WithDeadPaneRecorder(
				func(string, string, domain.StopSnapshot, domain.ObservedState) {
					// Runs after the checker's archival check and before its respawn.
					require.NoError(t, os.Remove(release))
					require.NoError(t, retire(live))
					retired = true
				}))
			checker.startedAt = time.Time{}

			require.NoError(t, os.WriteFile(release, []byte("3"), 0o600))
			require.NoError(t, wait.WaitForCondition(live.Terminal().PaneProcessDead,
				wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "pane dead"}))
			loaded, err := instance.FromInstanceDataDeferred(live.ToInstanceData())
			require.NoError(t, err)
			require.Equal(t, socket, loaded.TmuxServerSocket, "the copy must stay on the private tmux server")

			checker.checkInstances([]*instance.Instance{loaded})
			checker.checkInstances([]*instance.Instance{loaded})

			require.True(t, retired, "the recovery never reached the respawn")
			assert.Never(t, func() bool { return live.GetLifecycleStatus() == domain.Active },
				time.Second, 20*time.Millisecond)
		})
	}
}
