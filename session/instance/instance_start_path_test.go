package instance

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/restartguard"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

type lifecycleEventRecorder struct{ events []domain.LifecycleEvent }

func (r *lifecycleEventRecorder) OnLifecycleEvent(event domain.LifecycleEvent, _ string) {
	r.events = append(r.events, event)
}

// startPathProcessManager is a dead-until-started backend for driving Start without tmux.
type startPathProcessManager struct {
	*fakePauseResumeProcessManager
	attached bool
	closed   int
	// gate, when set, holds every Start call until it is closed.
	gate   chan struct{}
	starts atomic.Int32
	onExit func(string)
}

func newStartPathProcessManager(t *testing.T) *startPathProcessManager {
	t.Helper()
	return &startPathProcessManager{fakePauseResumeProcessManager: newFakePauseResumeProcessManager(t)}
}

func (f *startPathProcessManager) ResetExitOnce() {}
func (f *startPathProcessManager) SetOnExitCallback(fn func(string)) {
	f.onExit = fn
}
func (f *startPathProcessManager) AppendLaunchEnv(...string)  {}
func (f *startPathProcessManager) HasSession() bool           { return f.attached }
func (f *startPathProcessManager) Close() error               { f.closed++; f.attached = false; return nil }
func (f *startPathProcessManager) GetPanePID() (int32, error) { return 0, errors.New("no pane") }

func (f *startPathProcessManager) Start(string) error {
	f.starts.Add(1)
	if f.gate != nil {
		<-f.gate
	}
	f.attached = true
	f.alive = f.startErr == nil
	return f.startErr
}

func TestStart_should_RemoveWorktreeAndStop_When_FirstTimeSpawnFails(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	fixturetest.InitTestRepoForReviewQueue(t, repoPath)
	pm := newStartPathProcessManager(t)
	pm.startErr = errors.New("spawn refused")
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "first-spawn-fails",
			UUID:        "first-spawn-fails-uuid",
			Path:        repoPath,
			Program:     "sleep 300",
			Status:      domain.Creating,
			SessionType: domain.SessionTypeNewWorktree,
			Branch:      "first-spawn-fails",
			Permissions: domain.GetManagedPermissions(),
		})
		built.processManager = pm
		return built
	}()
	recorder := &lifecycleEventRecorder{}
	inst.RegisterLifecycleListener(recorder)

	err := inst.Start(true)

	require.ErrorContains(t, err, "failed to start new session")
	require.NotEmpty(t, inst.GitManager().GetWorktreePath())
	assert.NoDirExists(t, inst.GitManager().GetWorktreePath())
	assert.False(t, inst.Started())
	assert.NotEqual(t, domain.Active, inst.Status)
	assert.Equal(t, []domain.LifecycleEvent{domain.EventStopped}, recorder.events, "first-time cleanup is a full Destroy")
}

func TestStart_should_KeepWorktreeAndCloseAttachedPane_When_RestoreSpawnFails(t *testing.T) {
	t.Parallel()
	inst := startedWorktreeInstance(t, "restore-spawn-fails")
	pm := newStartPathProcessManager(t)
	pm.startErr = errors.New("spawn refused")
	inst.processManager = pm
	recorder := &lifecycleEventRecorder{}
	inst.RegisterLifecycleListener(recorder)

	err := inst.Start(false)

	require.ErrorContains(t, err, "cold restore Start failed")
	assert.DirExists(t, inst.GitManager().GetWorktreePath())
	assert.Equal(t, 1, pm.closed, "the pane this attempt attached is closed")
	assert.Empty(t, recorder.events, "a failed restore neither starts nor destroys")
}

func TestStart_should_RefuseBeforeSpawn_When_RestartStormCooldownArmed(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:   "storm",
			Program: "sleep 300",
			Path:    t.TempDir(),
		})
		built.processManager = pm
		return built
	}()
	for range restartguard.Threshold {
		inst.restartGuard.Track(func() string { return inst.Title })
	}

	err := inst.Start(false)

	require.ErrorContains(t, err, "crash loop")
	assert.Zero(t, pm.starts.Load())
}

func TestStart_should_WireExitCallback_When_SessionStarts(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "exit-wired",
			Program:     "sleep 300",
			Path:        t.TempDir(),
			Status:      domain.Creating,
			SessionType: domain.SessionTypeDirectory,
			Permissions: domain.GetManagedPermissions(),
		})
		built.processManager = pm
		return built
	}()
	recorder := &lifecycleEventRecorder{}
	inst.RegisterLifecycleListener(recorder)
	require.NoError(t, inst.Start(false))
	require.NotNil(t, pm.onExit)

	pm.onExit("pane died")

	assert.Equal(t, domain.Stopped, inst.GetLifecycleStatus())
	assert.Equal(t, []domain.LifecycleEvent{domain.EventStarted, domain.EventExited}, recorder.events)
}

// Concurrent Starts on a LiveInstance are serialized by the actor mailbox: the second
// waits for the first and then hot-attaches instead of spawning a second process.
func TestStart_should_SpawnOnce_When_CalledConcurrentlyOnLiveInstance(t *testing.T) {
	t.Parallel()
	pm := newStartPathProcessManager(t)
	pm.gate = make(chan struct{})
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "concurrent-start",
			Program:     "sleep 300",
			Path:        t.TempDir(),
			Status:      domain.Creating,
			SessionType: domain.SessionTypeDirectory,
			Permissions: domain.GetManagedPermissions(),
		})
		built.processManager = pm
		return built
	}()
	li := NewLiveInstance(inst)
	t.Cleanup(li.Stop)
	released := false
	release := func() {
		if !released {
			released = true
			close(pm.gate)
		}
	}
	t.Cleanup(release) // LIFO: opens the gate before Stop waits for the actor

	results := make(chan error, 2)
	go func() { results <- li.Start(false) }()
	wait.RequireEventually(t, func() bool { return pm.starts.Load() == 1 }, 5*time.Second, time.Millisecond, "first Start never spawned")
	go func() { results <- li.Start(false) }()
	wait.RequireEventually(t, func() bool { return len(li.mailbox) == 1 }, 5*time.Second, time.Millisecond, "second Start was not queued behind the first")
	release()

	for range 2 {
		select {
		case err := <-results:
			require.NoError(t, err)
		case <-time.After(10 * time.Second):
			t.Fatal("Start did not return")
		}
	}
	assert.EqualValues(t, 1, pm.starts.Load())
	assert.Equal(t, domain.Active, li.GetLifecycleStatus())
}
