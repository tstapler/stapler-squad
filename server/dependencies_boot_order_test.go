package server

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// Autonomous driver re-adoption must be the last boot-init step: before the instances are
// started, hot-restored and given controllers, a session about to become live still reports
// itself as not started and would lose its autonomous mode.
func TestStartInstanceBootInit_ShouldReadoptAutonomousDriversLast_WhenBootRuns(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	core, err := BuildCoreDepsWithOptions(BuildOptions{EntClient: session.NewTestEntRepository(t).GetEntClient()})
	require.NoError(t, err)
	svc, err := BuildServiceDeps(core)
	require.NoError(t, err)

	var mu sync.Mutex
	var steps []string
	reached := make(chan struct{})
	var once sync.Once
	svc.BootStepHook = func(step string) {
		mu.Lock()
		steps = append(steps, step)
		mu.Unlock()
		if step == "readopt" {
			once.Do(func() { close(reached) })
		}
	}

	rt, err := BuildRuntimeDeps(tmux.TmuxServerReady{}, svc, config.LoadConfig())
	require.NoError(t, err)
	t.Cleanup(rt.StopBootInit)

	select {
	case <-reached:
	case <-time.After(60 * time.Second):
		t.Fatal("boot init never reached the re-adoption step")
	}

	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, []string{"start_instances", "hot_restore", "controllers", "resume_drivers", "readopt"}, steps)
}
