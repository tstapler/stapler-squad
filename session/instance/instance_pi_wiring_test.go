package instance

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

func TestPiHost_should_ReadThisInstance_When_Asked(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "pi-title", Program: "/opt/pi", Path: "/repo"}
	host := piHost{inst}

	assert.Equal(t, "pi-title", host.Title())
	assert.Equal(t, "/opt/pi", host.Program())
	assert.Equal(t, "/repo", host.Path())
	// Not assert.Nil, which also accepts a nil pointer inside the interface.
	assert.True(t, host.StatusRegistrar() == nil, "no status manager must be a nil interface")

	manager := statusmgr.NewInstanceStatusManager()
	inst.SetStatusManager(manager)

	assert.Same(t, manager, host.StatusRegistrar())
}

// restartPiInstance restarts a started pi instance that has a recorded session ID.
func restartPiInstance(t *testing.T, piSupport bool) *Instance {
	t.Helper()
	original := config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, piSupport))
	t.Cleanup(func() { _ = config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, original) })
	f := newDisplayFixture(t)
	f.inst.Program = "pi"
	require.NoError(t, f.inst.Start(false))
	f.inst.piState.SetSessionID("abc123")

	require.NoError(t, f.inst.Restart(false, ""))

	return f.inst
}

// Other packages get SessionID and WithSession only, and cannot assert their way back to the
// component that starts, stops or suppresses the session.
func TestPi_should_ExposeOnlyTheConversation_When_CalledFromOutside(t *testing.T) {
	t.Parallel()
	inst := &Instance{}
	view := inst.Pi()

	assert.Empty(t, view.SessionID(), "zero value has no session")
	view.WithSession(func(d *domain.PiSessionData) { d.SessionID = "from-view" })
	assert.Equal(t, "from-view", inst.piState.SessionID(), "the view must write this instance's state")
	inst.piState.SetSessionID("from-state")
	assert.Equal(t, "from-state", view.SessionID())

	_, isState := view.(*pisession.State)
	assert.False(t, isState)
	_, widened := view.(interface{ SetSessionID(string) })
	assert.False(t, widened)
	_, widened = view.(interface{ Stop(pisession.Host) })
	assert.False(t, widened)
}

// Not parallel: it writes the process-global pi-support feature flag.
func TestRestartLaunchCommand_should_NeverHideThePiSession_When_BuiltConcurrently(t *testing.T) {
	original := config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, false))
	t.Cleanup(func() { _ = config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, original) })
	inst := &Instance{Title: "pi-concurrent-restart", Program: "pi"}
	inst.piState.SetSessionID("abc123")

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				cmd := inst.restartLaunchCommand("")
				assert.NotContains(t, cmd.ShellString(), "--session")
				assert.Equal(t, "abc123", inst.piState.SessionID())
			}
		}()
	}
	wg.Wait()
}

// Not parallel: both tests write the process-global pi-support feature flag.
func TestRestart_should_OmitThePiSessionButKeepIt_When_PiSupportOff(t *testing.T) {
	inst := restartPiInstance(t, false)

	assert.NotContains(t, inst.LaunchCommand, "--session")
	assert.Equal(t, "abc123", inst.Pi().SessionID())
}

func TestRestart_should_ResumeThePiSession_When_PiSupportOn(t *testing.T) {
	inst := restartPiInstance(t, true)

	assert.Contains(t, inst.LaunchCommand, "--session 'abc123'")
	assert.Equal(t, "abc123", inst.Pi().SessionID())
}
