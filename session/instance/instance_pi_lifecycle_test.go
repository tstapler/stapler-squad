package instance

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/claudectl"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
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
	inst := NewWithData(fields.Data{Title: title, Program: fakePi})
	inst.SetStatusManager(manager)
	inst.started().Store(true)
	t.Cleanup(inst.StopController)
	return inst, manager
}

func TestStartController_should_NotStartPi_When_SessionMayNotRun(t *testing.T) {
	for name, retire := range map[string]func(*Instance){
		"destroyed":   func(i *Instance) { i.destroyed.Store(true) },
		"not started": func(i *Instance) { i.started().Store(false) },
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
	inst.started().Store(false)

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
	inst := NewWithData(fields.Data{Title: "pi-roundtrip", Program: "pi", Path: dir})
	inst.piState.SetSessionID("pi-abc123")

	restored, err := FromInstanceDataDeferred(inst.ToInstanceData())

	require.NoError(t, err)
	assert.Equal(t, "pi-abc123", restored.Pi().SessionID())
}

// The ID is chosen at the first pi launch and saved at once, so a restart before the next full
// save still finds it; later launches reuse it and save nothing.
func TestLaunch_should_SaveTheChosenPiSessionID_Once(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "pi-first-launch", Program: "pi"})
	inst.piState.SetSupportedForTest(true)
	saved := make(chan domain.PiSessionData, 4)
	inst.SetPiSessionSavedCallback(func(d domain.PiSessionData) { saved <- d })

	_ = inst.launchCommand("")
	_ = inst.launchCommand("")
	inst.piSaves.closeAndWait(5 * time.Second)

	require.Len(t, saved, 1)
	got := <-saved
	assert.Equal(t, inst.Pi().SessionID(), got.SessionID)
	assert.NotEmpty(t, got.SessionID)
}

// The status-only run reports an ID of its own throwaway session; it must not be recorded or saved.
func TestPiStatusRun_should_NotRecordOrSaveItsHeaderID(t *testing.T) {
	inst, manager := startablePiInstance(t, "pi-header-ignored")
	require.NoError(t, os.WriteFile(inst.Program, []byte("#!/bin/sh\necho '{\"type\":\"session\",\"id\":\"from-header\"}'\necho '{\"type\":\"agent_start\"}'\nexec sleep 100\n"), 0o755))
	saved := make(chan domain.PiSessionData, 4)
	inst.SetPiSessionSavedCallback(func(d domain.PiSessionData) { saved <- d })

	require.NoError(t, inst.StartController())
	require.Eventually(t, func() bool {
		return manager.GetStatus(inst).ClaudeStatus == detection.StatusProcessing
	}, 15*time.Second, 10*time.Millisecond)

	assert.Empty(t, inst.Pi().SessionID())
	assert.Empty(t, saved)
}

func TestSessionIDChanged_should_SkipTheSave_When_InstanceIsDestroyed(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "pi-save-destroyed"})
	inst.piState.SetSessionID("abc123")
	saved := make(chan struct{}, 1)
	inst.SetPiSessionSavedCallback(func(domain.PiSessionData) { saved <- struct{}{} })
	inst.destroyed.Store(true)

	piHost{inst}.SessionIDChanged()
	inst.piSaves.closeAndWait(5 * time.Second)

	assert.Empty(t, saved)
}

// Add must not race Wait: once Destroy has begun to join the saves, a late one is refused.
func TestSessionIDChanged_should_StartNoSave_When_DestroyHasJoined(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "pi-save-late"})
	inst.piState.SetSessionID("abc123")
	saved := make(chan struct{}, 1)
	inst.SetPiSessionSavedCallback(func(domain.PiSessionData) { saved <- struct{}{} })
	inst.piSaves.closeAndWait(time.Second)

	piHost{inst}.SessionIDChanged()
	inst.piSaves.closeAndWait(time.Second)

	assert.Empty(t, saved)
}

func TestDestroy_should_WaitForAnInFlightPiSave(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "pi-save-join"})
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
	f.inst.started().Store(false)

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
			inst := NewWithData(fields.Data{Title: "ctrl-old-title", Program: "claude"})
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
