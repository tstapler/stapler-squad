package session

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/session/tymux"
)

func restoredPausedData(t *testing.T, title string) domain.InstanceData {
	t.Helper()
	return domain.InstanceData{Title: title, Path: t.TempDir(), Program: "claude", Status: domain.Paused}
}

// A session persisted before its per-session tymux override existed has an empty
// Backend; restore must still honor the override instead of falling to the global tmux default.
func TestFromInstanceData_EmptyBackend_HonorsTymuxSessionOverride(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	force := true
	require.NoError(t, config.LoadConfig().SetTymuxSessionOverride(tmux.NewSessionName("dotfiles", tmux.TmuxPrefix).String(), &force))

	inst, err := instance.FromInstanceDataDeferred(restoredPausedData(t, "dotfiles"))

	require.NoError(t, err)
	assert.Equal(t, domain.BackendTymux, inst.Backend)
	_, isTymux := inst.ProcessManagerForTest().(*procbackend.TymuxBackend)
	assert.True(t, isTymux, "process manager must be a TymuxBackend, got %T", inst.ProcessManagerForTest())
}

func TestFromInstanceData_EmptyBackend_NoOverride_StaysOnDefault(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())

	inst, err := instance.FromInstanceDataDeferred(restoredPausedData(t, "no-override"))

	require.NoError(t, err)
	assert.Empty(t, inst.Backend, "no override means the backend stays unpinned")
	_, isTmux := inst.ProcessManagerForTest().(*procbackend.TmuxBackend)
	assert.True(t, isTmux)
}

// BUG-113: a restored tymux session whose tymuxd-side session is gone falls back to
// Start, which must carry the program rather than let tymuxd spawn a bare $SHELL.
func TestFromInstanceData_TymuxBackend_SetsBaselineCommand(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	fake := &procbackendtest.FakeTymuxManagerForSetCommand{}
	procbackend.SetTymuxManagerFactoryForTest(t, func() tymux.TymuxManager { return fake })
	data := restoredPausedData(t, "tymux-restore")
	data.Backend = domain.BackendTymux

	_, err := instance.FromInstanceDataDeferred(data)

	require.NoError(t, err)
	assert.Equal(t, "claude", fake.GotCommand)
}

// wireTmuxSession must reach every backend through ProcessManager.WireLaunch; before it
// did, Resume skipped non-tmux backends and tymux relaunched without --resume.
func TestWireTmuxSession_DeliversLaunchCommandToTymuxBackend(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	fake := &procbackendtest.FakeTymuxManagerForSetCommand{}
	inst := instance.NewWithData(fields.Data{Title: "wire-tymux", Path: t.TempDir(), Program: "claude", Backend: domain.BackendTymux})
	inst.SetProcessManagerForTest(procbackend.NewTymuxBackend(fake))

	inst.WireTmuxSessionForTest(proccontract.ShellLaunch("claude --resume abc"))

	assert.Equal(t, "claude --resume abc", fake.GotCommand)
}

func TestWireTmuxSession_InstallsTmuxSessionOnTmuxBackend(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	mgr := &procbackend.TmuxProcessManager{}
	inst := instance.NewWithData(fields.Data{Title: "wire-tmux", Path: t.TempDir(), Program: "claude"})
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(mgr))

	inst.WireTmuxSessionForTest(proccontract.ShellLaunch("claude"))

	assert.NotNil(t, mgr.Session())
}

// deadTymuxManager reports no live session so restore branches that probe liveness don't panic.
type deadTymuxManager struct {
	procbackendtest.FakeTymuxManagerForSetCommand
}

func (*deadTymuxManager) IsAlive() bool { return false }

// Every persisted status takes its own branch in instanceFromData; each must hand the
// program to a tymux backend, or that branch regresses to a bare $SHELL (BUG-113).
func TestFromInstanceData_EveryStatusBranch_WiresTymuxCommand(t *testing.T) {
	for _, status := range []domain.Status{domain.Paused, domain.Stopped, domain.Hibernated, domain.Crashed, domain.Active} {
		t.Run(status.String(), func(t *testing.T) {
			t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
			fake := &deadTymuxManager{}
			procbackend.SetTymuxManagerFactoryForTest(t, func() tymux.TymuxManager { return fake })
			data := restoredPausedData(t, "branch-"+status.String())
			data.Status = status
			data.Backend = domain.BackendTymux

			_, err := instance.FromInstanceDataDeferred(data)

			require.NoError(t, err)
			assert.Equal(t, "claude", fake.GotCommand)
		})
	}
}

// A legacy session persisted with no Backend was created as tmux. Flipping the global tymux
// flag later must not silently re-route it (and its stream) to tymux.
func TestFromInstanceData_EmptyBackend_GlobalTymux_StaysTmux(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	on := true
	require.NoError(t, config.LoadConfig().SetTymuxGlobalOverride(&on))

	inst, err := instance.FromInstanceDataDeferred(restoredPausedData(t, "legacy-tmux"))

	require.NoError(t, err)
	assert.Equal(t, domain.BackendTmux, inst.Backend, "legacy sessions are pinned to tmux")
	_, isTmux := inst.ProcessManagerForTest().(*procbackend.TmuxBackend)
	assert.True(t, isTmux, "process manager must stay a TmuxBackend, got %T", inst.ProcessManagerForTest())
}

// An empty persisted Backend means tmux whatever the global selection, including "native".
func TestFromInstanceData_EmptyBackend_GlobalNative_StaysTmux(t *testing.T) {
	t.Setenv("STAPLER_SQUAD_TEST_DIR", t.TempDir())
	cfg := config.LoadConfig()
	cfg.ProcessManagerBackend = string(domain.BackendNative)
	require.NoError(t, config.SaveConfig(cfg))

	inst, err := instance.FromInstanceDataDeferred(restoredPausedData(t, "legacy-native"))

	require.NoError(t, err)
	assert.Equal(t, domain.BackendTmux, inst.Backend)
	_, isTmux := inst.ProcessManagerForTest().(*procbackend.TmuxBackend)
	assert.True(t, isTmux, "process manager must stay a TmuxBackend, got %T", inst.ProcessManagerForTest())
}
