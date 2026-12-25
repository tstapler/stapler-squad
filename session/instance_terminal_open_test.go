package session

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// A paused session loaded after a restart has a fresh handle, so nothing about the handle
// stops an open terminal from relaunching it.
func TestRestoreProcess_should_NotRelaunch_When_LoadedSessionIsPaused(t *testing.T) {
	t.Parallel()
	socket := fixturetest.ColdRestoreSocket(t)
	inst, err := instance.FromInstanceData(domain.InstanceData{
		Title: "paused-load", Path: t.TempDir(), Program: "sleep 60", Status: domain.Paused,
		SessionType: domain.SessionTypeDirectory, TmuxPrefix: "test_paused_", TmuxServerSocket: socket,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = inst.Destroy() })

	err = inst.RestoreProcess(inst.ActiveDir())

	require.ErrorIs(t, err, instance.ErrSessionRetired)
	require.Error(t, safeexec.CommandContext(context.Background(), tmux.Binary(), "-L", socket, "list-sessions").Run(), "no tmux session was created")
}

// blockingClose holds Restart between retiring the old handle and starting the new session.
type blockingClose struct {
	swappableTmuxManager
	closing, release chan struct{}
}

func (m blockingClose) Close() error {
	close(m.closing)
	<-m.release
	return m.swappableTmuxManager.Close()
}

func TestRestoreProcess_should_WaitForRestart_When_TerminalOpensDuringOne(t *testing.T) {
	t.Parallel()
	mock := &procbackendtest.MockTmuxManager{HasSessionReturn: true, SessionReturn: retiredHandle(t)}
	manager := blockingClose{swappableTmuxManager{mock}, make(chan struct{}), make(chan struct{})}
	inst := instance.NewWithData(fields.Data{Title: "t", Path: t.TempDir(), Program: "echo", Status: domain.Active, TmuxServerSocket: "ssq-test-retired"}).
		WithProcessManagerForTest(procbackend.NewTmuxBackend(manager))
	inst.SetStartedForTest(true)

	restarted, restored := make(chan error, 1), make(chan error, 1)
	go func() { restarted <- inst.Restart(false, "") }()
	<-manager.closing
	go func() { restored <- inst.RestoreProcess(inst.Path) }()

	select {
	case <-restored:
		t.Error("RestoreProcess ran while Restart was between kill and start")
	case <-time.After(200 * time.Millisecond):
	}
	close(manager.release)
	require.NoError(t, <-restarted)
	select {
	case err := <-restored:
		assert.NoError(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("RestoreProcess did not return after Restart finished")
	}
}
