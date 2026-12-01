package instance

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

// startablePiInstance is a started pi instance whose "pi" is a sleeping stand-in script.
// Callers must not be parallel: the pi-support flag is process-global.
func startablePiInstance(t *testing.T, title string) (*Instance, *statusmgr.InstanceStatusManager) {
	t.Helper()
	original := config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, true))
	t.Cleanup(func() { _ = config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, original) })
	fakePi := writeFakePiBinary(t)
	t.Setenv("PID_LOG_FILE", fakePi+".pids")
	manager := statusmgr.NewInstanceStatusManager()
	inst := &Instance{Title: title, Program: fakePi}
	inst.SetStatusManager(manager)
	inst.started.Store(true)
	t.Cleanup(inst.StopController)
	return inst, manager
}

func TestStartController_should_NotStartPi_When_SessionMayNotRun(t *testing.T) {
	for name, retire := range map[string]func(*Instance){
		"destroyed":   func(i *Instance) { i.destroyed.Store(true) },
		"not started": func(i *Instance) { i.started.Store(false) },
		"archived": func(i *Instance) {
			now := time.Now()
			i.ArchivedAt = &now
		},
	} {
		t.Run(name, func(t *testing.T) {
			inst, _ := startablePiInstance(t, "pi-may-not-run")
			retire(inst)

			require.NoError(t, inst.StartController())

			assert.False(t, inst.piState.Running())
			assert.NoFileExists(t, inst.Program+".pids")
		})
	}
}

func TestDestroy_should_StopThePiSource_When_InstanceWasNeverStarted(t *testing.T) {
	inst, manager := startablePiInstance(t, "pi-destroy-unstarted")
	require.NoError(t, inst.StartController())
	require.True(t, inst.piState.Running())
	inst.started.Store(false)

	require.NoError(t, inst.Destroy())

	assert.False(t, inst.piState.Running())
	_, registered := manager.GetPiStatusSource("pi-destroy-unstarted")
	assert.False(t, registered)
}

func TestRename_should_MoveThePiStatusRegistration_When_PiIsRunning(t *testing.T) {
	for name, rename := range map[string]func(*Instance, string) error{
		"Rename":         (*Instance).Rename,
		"SetTitleDirect": func(i *Instance, title string) error { i.SetTitleDirect(title); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			inst, manager := startablePiInstance(t, "pi-old-title")
			require.NoError(t, inst.StartController())

			require.NoError(t, rename(inst, "pi-new-title"))

			_, underNew := manager.GetPiStatusSource("pi-new-title")
			_, underOld := manager.GetPiStatusSource("pi-old-title")
			assert.True(t, underNew, "registered under the new title")
			assert.False(t, underOld, "old title dropped")

			inst.StopController()
			_, underNew = manager.GetPiStatusSource("pi-new-title")
			assert.False(t, underNew, "stop unregisters")
		})
	}
}

func TestPiSessionID_should_SurviveSerialization_When_ReloadedAfterRestart(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	inst := &Instance{Title: "pi-roundtrip", Program: "pi", Path: dir}
	inst.piState.SetSessionExistsForTest(func(string) bool { return true })
	inst.piState.SetSessionID("pi-abc123")

	restored, err := FromInstanceDataDeferred(inst.ToInstanceData())

	require.NoError(t, err)
	assert.Equal(t, "pi-abc123", restored.Pi().SessionID())
}

// startPiReportingHeader starts a pi that prints a session header, with the session file check
// answered by fileExists, and returns what the saved callback receives.
func startPiReportingHeader(t *testing.T, title string, fileExists bool) (*Instance, chan domain.PiSessionData) {
	t.Helper()
	inst, _ := startablePiInstance(t, title)
	require.NoError(t, os.WriteFile(inst.Program, []byte("#!/bin/sh\necho '{\"type\":\"session\",\"id\":\"from-header\"}'\nexec sleep 100\n"), 0o755))
	inst.piState.SetSessionExistsForTest(func(string) bool { return fileExists })
	saved := make(chan domain.PiSessionData, 4)
	inst.SetPiSessionSavedCallback(func(d domain.PiSessionData) { saved <- d })
	require.NoError(t, inst.StartController())
	return inst, saved
}

func TestPiSessionID_should_FireTheSavedCallback_When_ThePiSessionFileExists(t *testing.T) {
	_, saved := startPiReportingHeader(t, "pi-saved-callback", true)

	select {
	case got := <-saved:
		assert.Equal(t, "from-header", got.SessionID)
	case <-time.After(15 * time.Second):
		t.Fatal("a resumable pi session id never asked to be persisted")
	}
}

// The status-only run reports an ID without writing a file; persisting it is the BLOCKER.
func TestPiSessionID_should_NotBePersisted_When_NoPiSessionFileExists(t *testing.T) {
	inst, saved := startPiReportingHeader(t, "pi-saved-no-file", false)
	require.Eventually(t, func() bool { return inst.piState.SessionID() == "from-header" }, 15*time.Second, 10*time.Millisecond)

	select {
	case got := <-saved:
		t.Fatalf("persisted a pi session with no file: %+v", got)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestSessionIDChanged_should_SkipTheSave_When_InstanceIsDestroyed(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "pi-save-destroyed"}
	inst.piState.SetSessionExistsForTest(func(string) bool { return true })
	inst.piState.SetSessionID("abc123")
	saved := make(chan struct{}, 1)
	inst.SetPiSessionSavedCallback(func(domain.PiSessionData) { saved <- struct{}{} })
	inst.destroyed.Store(true)

	piHost{inst}.SessionIDChanged()
	inst.piSaves.Wait()

	assert.Empty(t, saved)
}

func TestDestroy_should_WaitForAnInFlightPiSave(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "pi-save-join"}
	inst.piState.SetSessionExistsForTest(func(string) bool { return true })
	inst.piState.SetSessionID("abc123")
	release, entered := make(chan struct{}), make(chan struct{})
	inst.SetPiSessionSavedCallback(func(domain.PiSessionData) {
		close(entered)
		<-release
	})
	piHost{inst}.SessionIDChanged()
	<-entered
	// destroyed is set by Destroy itself, so the save began before it.
	destroyed := make(chan error, 1)
	go func() { destroyed <- inst.Destroy() }()

	select {
	case <-destroyed:
		t.Fatal("Destroy returned while a pi save was still writing")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	require.NoError(t, <-destroyed)
}

func TestArchive_should_StopARunningPiSource(t *testing.T) {
	inst, manager := startablePiInstance(t, "pi-archive")
	require.NoError(t, inst.StartController())
	require.True(t, inst.piState.Running())

	inst.SetArchivedAt(ptrTime(time.Now()))

	assert.False(t, inst.piState.Running())
	_, registered := manager.GetPiStatusSource("pi-archive")
	assert.False(t, registered)
}

func ptrTime(t time.Time) *time.Time { return &t }

// A restart that recovers a Failed session starts a process before it marks the session
// started; the controller refuses an unstarted instance, so pi would never get its status source.
func TestRestart_should_StartThePiSource_When_RecoveringAFailedSession(t *testing.T) {
	original := config.LoadConfig().GetFeatureFlag(config.FeaturePiSupport)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, true))
	t.Cleanup(func() { _ = config.LoadConfig().SetFeatureFlag(config.FeaturePiSupport, original) })
	fakePi := writeFakePiBinary(t)
	t.Setenv("PID_LOG_FILE", fakePi+".pids")
	f := newDisplayFixture(t)
	f.inst.Program = fakePi
	f.inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	t.Cleanup(f.inst.StopController)
	require.NoError(t, f.inst.Start(false))
	f.inst.ForceStatus(domain.PermanentlyFailed)
	f.inst.started.Store(false)

	require.NoError(t, f.inst.Restart(false, ""))

	assert.True(t, f.inst.piState.Running())
}

func TestRename_should_MoveTheClaudeControllerRegistration(t *testing.T) {
	t.Parallel()
	for name, rename := range map[string]func(*Instance, string) error{
		"Rename":         (*Instance).Rename,
		"SetTitleDirect": func(i *Instance, title string) error { i.SetTitleDirect(title); return nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			manager := statusmgr.NewInstanceStatusManager()
			inst := &Instance{Title: "ctrl-old-title", Program: "claude"}
			inst.SetStatusManager(manager)
			ctrl := &claudectl.ClaudeController{}
			manager.RegisterController("ctrl-old-title", ctrl)
			inst.SetControllerForTest(ctrl)

			require.NoError(t, rename(inst, "ctrl-new-title"))

			_, underNew := manager.GetController("ctrl-new-title")
			_, underOld := manager.GetController("ctrl-old-title")
			assert.True(t, underNew)
			assert.False(t, underOld)
		})
	}
}
