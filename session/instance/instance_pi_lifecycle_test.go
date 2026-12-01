package instance

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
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
	inst.piState.SetSessionID("pi-abc123")

	restored, err := FromInstanceDataDeferred(inst.ToInstanceData())

	require.NoError(t, err)
	assert.Equal(t, "pi-abc123", restored.Pi().SessionID())
}

func TestPiSessionID_should_FireTheSavedCallback_When_ObservedFromTheSubprocess(t *testing.T) {
	inst, _ := startablePiInstance(t, "pi-saved-callback")
	require.NoError(t, os.WriteFile(inst.Program, []byte("#!/bin/sh\necho '{\"type\":\"session\",\"id\":\"from-header\"}'\nexec sleep 100\n"), 0o755))
	saved := make(chan struct{}, 1)
	inst.SetClaudeSessionIDSavedCallback(func() { saved <- struct{}{} })

	require.NoError(t, inst.StartController())

	select {
	case <-saved:
	case <-time.After(15 * time.Second):
		t.Fatal("a discovered pi session id never asked to be persisted")
	}
}
