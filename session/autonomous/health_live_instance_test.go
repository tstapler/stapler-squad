package autonomous

import (
	"os"
	"path/filepath"
	"sync"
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

type liveExits struct {
	mu      sync.Mutex
	reasons []string
}

func (l *liveExits) OnLifecycleEvent(event domain.LifecycleEvent, reason string) {
	if event == domain.EventStarted {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reasons = append(l.reasons, reason)
}

func (l *liveExits) seen() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.reasons...)
}

// liveAndCopy is a running instance plus what the checker's storage load yields for it: a
// separate copy. Both name the same private tmux server, so nothing reaches the default one.
type liveAndCopy struct {
	live    *instance.Instance
	checker *SessionHealthChecker
	exits   *liveExits
	socket  string
	release string
}

func newLiveAndCopy(t *testing.T) *liveAndCopy {
	t.Helper()
	if testing.Short() {
		t.Skip("starts real tmux sessions")
	}
	socket := testutil.CreateIsolatedTmuxServer(t).GetSocketName()
	dir := t.TempDir()
	script := filepath.Join(dir, "program.sh")
	require.NoError(t, os.WriteFile(script, []byte("#!/bin/sh\nwhile [ ! -s \"$1\" ]; do sleep 0.05; done\nexit \"$(cat \"$1\")\"\n"), 0o755))
	release := filepath.Join(dir, "release")
	live, err := instance.NewInstance(instance.InstanceOptions{
		Title: "health-" + uuid.NewString()[:8], Path: dir, Program: script + " " + release,
		SessionType: domain.SessionTypeDirectory, TmuxPrefix: "test_health_", TmuxServerSocket: socket,
	})
	require.NoError(t, err)
	require.NoError(t, live.Start(true))
	t.Cleanup(func() { _ = live.Destroy() })
	live.SetStatusManager(statusmgr.NewInstanceStatusManager())
	require.NoError(t, live.StartController())
	exits := &liveExits{}
	live.RegisterLifecycleListener(exits)

	checker := NewSessionHealthChecker(nil, WithLiveInstances(func(id string) *instance.Instance {
		if id == live.UUID {
			return live
		}
		return nil
	}))
	checker.startedAt = time.Time{}
	return &liveAndCopy{live: live, checker: checker, exits: exits, socket: socket, release: release}
}

func (f *liveAndCopy) exitProgram(t *testing.T, code string) {
	t.Helper()
	require.NoError(t, os.WriteFile(f.release, []byte(code), 0o600))
	require.NoError(t, wait.WaitForCondition(f.live.Terminal().PaneProcessDead,
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "pane dead"}))
}

func (f *liveAndCopy) tick(t *testing.T) {
	t.Helper()
	loaded, err := instance.FromInstanceDataDeferred(f.live.ToInstanceData())
	require.NoError(t, err)
	require.NotEmpty(t, f.socket)
	require.Equal(t, f.socket, loaded.TmuxServerSocket, "the copy must stay on the private tmux server")
	require.NotSame(t, f.live, loaded)
	f.checker.checkInstances([]*instance.Instance{loaded})
}

func TestHealthCheck_should_StopTheLiveInstance_When_ItsProgramExitedNormally(t *testing.T) {
	t.Parallel()
	f := newLiveAndCopy(t)
	f.exitProgram(t, "0")

	f.tick(t)
	f.tick(t)

	assert.Equal(t, domain.Stopped, f.live.GetLifecycleStatus())
	assert.Equal(t, []string{"dead-pane-exited-normally"}, f.exits.seen())
}

func TestHealthCheck_should_RespawnTheLiveInstance_When_ItsProgramCrashed(t *testing.T) {
	t.Parallel()
	f := newLiveAndCopy(t)
	before := f.live.GetController()
	f.exitProgram(t, "3")

	f.tick(t)
	require.NoError(t, os.Remove(f.release))
	f.tick(t)

	require.NoError(t, wait.WaitForCondition(
		func() bool { return f.live.Terminal().TmuxAlive() && !f.live.Terminal().PaneProcessDead() },
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "respawned"}))
	require.NotNil(t, f.live.GetController())
	assert.NotSame(t, before, f.live.GetController())
	assert.Never(t, func() bool { return len(f.exits.seen()) > 0 }, 500*time.Millisecond, 20*time.Millisecond, "a respawn is not an exit")
}
