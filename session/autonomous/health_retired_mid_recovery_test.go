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

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// retireActions do to the running instance what the user-facing handlers do before they persist it.
var retireActions = map[string]func(*instance.Instance) error{
	"archive": func(i *instance.Instance) error {
		i.SetArchivedAtIfNilAndStop(time.Now())
		return i.KillSession()
	},
	"stop":  (*instance.Instance).StopByUser,
	"pause": (*instance.Instance).Pause,
	"hibernate": func(i *instance.Instance) error {
		if err := i.Hibernate(context.Background()); err != nil {
			return err
		}
		instance.JoinHibernation(i)
		return nil
	},
}

type retireFixture struct {
	storage *session.Storage
	live    *instance.Instance
	socket  string
	release string
}

// newRetireFixture starts a persisted session on a private tmux server. Its program exits with the
// code written to fixture.release.
func newRetireFixture(t *testing.T) *retireFixture {
	t.Helper()
	if testing.Short() {
		t.Skip("starts real tmux sessions")
	}
	server := testutil.CreateIsolatedTmuxServer(t)
	socket := server.GetSocketName()
	require.NotEmpty(t, socket)
	// Keeps the server up once the session under test is gone; the checker skips a down server.
	_, err := server.CreateSession("keeper", "sleep 600")
	require.NoError(t, err)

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

	storage, err := session.NewStorageWithRepository(session.NewTestEntRepository(t))
	require.NoError(t, err)
	require.NoError(t, storage.AddInstance(live))
	return &retireFixture{storage: storage, live: live, socket: socket, release: release}
}

// copyOfLive is the throwaway instance a health-check tick recovers.
func (f *retireFixture) copyOfLive(t *testing.T) *instance.Instance {
	t.Helper()
	loaded, err := instance.FromInstanceDataDeferred(f.live.ToInstanceData())
	require.NoError(t, err)
	require.Equal(t, f.socket, loaded.TmuxServerSocket, "the copy must stay on the private tmux server")
	require.Equal(t, f.live.GetTmuxSessionName(), loaded.GetTmuxSessionName())
	return loaded
}

func (f *retireFixture) retire(t *testing.T, action string) {
	t.Helper()
	require.NoError(t, retireActions[action](f.live))
	require.NoError(t, f.storage.SaveInstances([]*instance.Instance{f.live}))
}

func (f *retireFixture) crashPane(t *testing.T) {
	t.Helper()
	require.NoError(t, os.WriteFile(f.release, []byte("3"), 0o600))
	require.NoError(t, wait.WaitForCondition(f.live.Terminal().PaneProcessDead,
		wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "pane dead"}))
	// The respawned program reads the same file; empty it so the new pane stays up.
	require.NoError(t, os.Remove(f.release))
}

func (f *retireFixture) paneExists(t *testing.T) bool {
	t.Helper()
	sessions, err := tmux.NewRealSocketQuerier().ListSessions(f.socket)
	require.NoError(t, err)
	return sessions[f.live.GetTmuxSessionName()]
}

// assertNoRecoveredPane checks nothing was left running and the stored record still reads as the user left it.
func (f *retireFixture) assertNoRecoveredPane(t *testing.T, want *domain.InstanceData) {
	t.Helper()
	assert.False(t, f.paneExists(t), "a retired session must not be left with a live pane")
	assert.NotEqual(t, domain.Active, f.live.GetLifecycleStatus(), "the running instance must not come back")
	got, err := f.storage.FindInstanceDataByID(f.live.UUID)
	require.NoError(t, err)
	assert.Equal(t, want.Status, got.Status)
	assert.Equal(t, want.ArchivedAt, got.ArchivedAt)
}

func (f *retireFixture) record(t *testing.T) *domain.InstanceData {
	t.Helper()
	data, err := f.storage.FindInstanceDataByID(f.live.UUID)
	require.NoError(t, err)
	return data
}

func TestHealthRecovery_should_LeaveNoPane_When_SessionIsRetiredBeforeDeadPaneRespawn(t *testing.T) {
	t.Parallel()
	for action := range retireActions {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			var left *domain.InstanceData
			checker := NewSessionHealthChecker(f.storage, WithDeadPaneRecorder(
				func(string, string, domain.StopSnapshot, domain.ObservedState) {
					// Runs after the tick's archival check and before its respawn.
					f.retire(t, action)
					left = f.record(t)
				}))
			checker.startedAt = time.Time{}
			f.crashPane(t)
			loaded := f.copyOfLive(t)

			checker.checkInstances([]*instance.Instance{loaded})
			checker.checkInstances([]*instance.Instance{loaded})

			require.NotNil(t, left, "the recovery never reached the respawn")
			f.assertNoRecoveredPane(t, left)
		})
	}
}

func TestHealthRecovery_should_LeaveNoPane_When_SessionIsRetiredBeforeMissingSessionRecreate(t *testing.T) {
	t.Parallel()
	for action := range retireActions {
		t.Run(action, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			checker := NewSessionHealthChecker(f.storage)
			loaded := f.copyOfLive(t) // loaded while Active, as at the start of a tick
			f.retire(t, action)
			require.False(t, f.paneExists(t))
			left := f.record(t)

			checker.checkInstances([]*instance.Instance{loaded})
			results := checker.checkInstances([]*instance.Instance{loaded})

			require.Len(t, results, 1)
			assert.False(t, results[0].RecoveryAttempted)
			f.assertNoRecoveredPane(t, left)
		})
	}
}

// A change landing after the last pre-start check: the new pane must be closed again.
func TestHealthRecovery_should_CloseTheNewPane_When_SessionIsRetiredDuringStart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		action   string
		deadPane bool
	}{
		{"archive", false},
		{"stop", false},
		{"pause", false},
		{"hibernate", false},
		{"archive", true},
		{"pause", true},
		{"hibernate", true},
		{"delete", false},
		{"delete", true},
		// Not "stop" after a dead-pane kill: see retiredSinceLoad's ownKill.
	}
	for _, tc := range cases {
		name := tc.action + "/missing_session"
		if tc.deadPane {
			name = tc.action + "/dead_pane"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			checker := NewSessionHealthChecker(f.storage)
			checker.startedAt = time.Time{}
			var left *domain.InstanceData
			retired := false
			checker.beforeStart = func() {
				retired = true
				if tc.action == "delete" {
					f.delete(t)
					return
				}
				f.retire(t, tc.action)
				left = f.record(t)
			}
			if tc.deadPane {
				f.crashPane(t)
			}
			loaded := f.copyOfLive(t)
			if !tc.deadPane {
				require.NoError(t, f.live.KillSession())
			}

			checker.checkInstances([]*instance.Instance{loaded})
			results := checker.checkInstances([]*instance.Instance{loaded})

			require.True(t, retired, "the recovery never reached the start")
			require.Len(t, results, 1)
			assert.False(t, results[0].RecoveryAttempted)
			if tc.action == "delete" {
				assert.False(t, f.paneExists(t), "a deleted session must not be left with a live pane")
				return
			}
			f.assertNoRecoveredPane(t, left)
		})
	}
}

func (f *retireFixture) delete(t *testing.T) {
	t.Helper()
	require.NoError(t, f.live.Destroy())
	require.NoError(t, f.storage.DeleteInstance(f.live.Title))
}

// A row written before UUIDs existed gets a fresh UUID on every load, so only its title finds it.
func TestHealthRecovery_should_UseTheTitle_When_TheStoredRowHasNoUUID(t *testing.T) {
	t.Parallel()
	for name, archived := range map[string]bool{"recovers": false, "respects_archive": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			repo := session.NewTestEntRepository(t)
			storage, err := session.NewStorageWithRepository(repo)
			require.NoError(t, err)
			data := f.live.ToInstanceData()
			data.UUID = ""
			require.NoError(t, repo.Create(context.Background(), data))
			loaded, err := instance.FromInstanceDataDeferred(data)
			require.NoError(t, err)
			require.NotEmpty(t, loaded.UUID)
			require.Equal(t, f.socket, loaded.TmuxServerSocket)
			t.Cleanup(func() { _ = loaded.KillSession() })
			if archived {
				done, err := storage.ArchiveInstanceDataByID(data.Title, time.Now())
				require.NoError(t, err)
				require.True(t, done)
			}
			require.NoError(t, f.live.KillSession())
			checker := NewSessionHealthChecker(storage)

			checker.checkInstances([]*instance.Instance{loaded})
			results := checker.checkInstances([]*instance.Instance{loaded})

			require.Len(t, results, 1)
			assert.Equal(t, !archived, results[0].RecoverySuccess, "actions: %v", results[0].Actions)
			assert.Equal(t, !archived, f.paneExists(t))
		})
	}
}

// A record that cannot be read before the kill leaves the dead pane and its status alone.
func TestHealthRecovery_should_LeaveTheDeadPane_When_TheRecordIsUnreadableBeforeTheKill(t *testing.T) {
	t.Parallel()
	for name, grace := range map[string]bool{"post_grace": false, "startup_grace": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			repo := session.NewTestEntRepository(t)
			storage, err := session.NewStorageWithRepository(repo)
			require.NoError(t, err)
			require.NoError(t, storage.AddInstance(f.live))
			checker := NewSessionHealthChecker(storage, WithDeadPaneRecorder(
				func(string, string, domain.StopSnapshot, domain.ObservedState) {
					require.NoError(t, repo.Close())
				}))
			if !grace {
				checker.startedAt = time.Time{}
			}
			f.crashPane(t)
			loaded := f.copyOfLive(t)

			checker.checkInstances([]*instance.Instance{loaded})
			results := checker.checkInstances([]*instance.Instance{loaded})

			require.Len(t, results, 1)
			assert.False(t, results[0].RecoverySuccess, "actions: %v", results[0].Actions)
			assert.True(t, f.paneExists(t), "the dead pane must be kept")
			assert.Equal(t, domain.Active, loaded.GetLifecycleStatus())
		})
	}
}

// The title's tmux name now belongs to a newer session, so closing by name would kill its pane.
func TestHealthRecovery_should_LeaveThePane_When_TheTitleIsRecreatedDuringStart(t *testing.T) {
	t.Parallel()
	f := newRetireFixture(t)
	checker := NewSessionHealthChecker(f.storage)
	loaded := f.copyOfLive(t)
	require.NoError(t, f.live.KillSession())
	var newer *instance.Instance
	checker.beforeStart = func() {
		require.NoError(t, f.storage.DeleteInstance(f.live.Title))
		var err error
		newer, err = instance.NewInstance(instance.InstanceOptions{
			Title: f.live.Title, Path: t.TempDir(), Program: "sleep 600",
			SessionType: domain.SessionTypeDirectory, TmuxPrefix: "test_retire_", TmuxServerSocket: f.socket,
		})
		require.NoError(t, err)
		require.NoError(t, newer.Start(true))
		require.NoError(t, f.storage.AddInstance(newer))
	}
	t.Cleanup(func() {
		if newer != nil {
			_ = newer.Destroy()
		}
	})

	checker.checkInstances([]*instance.Instance{loaded})
	checker.checkInstances([]*instance.Instance{loaded})

	require.NotNil(t, newer, "the recovery never reached the start")
	require.Equal(t, f.live.GetTmuxSessionName(), newer.GetTmuxSessionName())
	assert.True(t, f.paneExists(t), "the newer session's pane must survive")
}

// exitSaver persists the running instance when it sees its process exit, as the server does.
type exitSaver struct {
	storage *session.Storage
	live    *instance.Instance
}

func (s exitSaver) OnLifecycleEvent(event domain.LifecycleEvent, _ string) {
	if event == domain.EventExited {
		_ = s.storage.SaveInstances([]*instance.Instance{s.live})
	}
}

// The checker's own dead-pane kill reaches the running instance as an exit. The Stopped it
// records is not a user action and must not cancel the respawn.
func TestHealthRecovery_should_KeepTheRespawnedPane_When_ItsOwnKillRecordsStopped(t *testing.T) {
	t.Parallel()
	f := newRetireFixture(t)
	f.live.SetStatusManager(statusmgr.NewInstanceStatusManager())
	f.live.RegisterLifecycleListener(exitSaver{f.storage, f.live})
	require.NoError(t, f.live.StartController())
	checker := NewSessionHealthChecker(f.storage)
	checker.startedAt = time.Time{}
	checker.beforeStart = func() {
		require.NoError(t, wait.WaitForCondition(func() bool { return f.record(t).Status == domain.Stopped },
			wait.WaitConfig{Timeout: 20 * time.Second, PollInterval: 20 * time.Millisecond, Description: "exit persisted"}))
	}
	f.crashPane(t)
	loaded := f.copyOfLive(t)
	t.Cleanup(func() { _ = loaded.KillSession() })

	checker.checkInstances([]*instance.Instance{loaded})
	results := checker.checkInstances([]*instance.Instance{loaded})

	require.Len(t, results, 1)
	assert.True(t, results[0].RecoverySuccess, "actions: %v", results[0].Actions)
	assert.True(t, f.paneExists(t))
}

func TestHealthRecovery_should_NotStartAPane_When_TheRecordIsDeleted(t *testing.T) {
	t.Parallel()
	f := newRetireFixture(t)
	checker := NewSessionHealthChecker(f.storage)
	loaded := f.copyOfLive(t)
	require.NoError(t, f.live.KillSession())
	require.NoError(t, f.storage.DeleteInstance(f.live.Title))

	checker.checkInstances([]*instance.Instance{loaded})
	checker.checkInstances([]*instance.Instance{loaded})

	assert.False(t, f.paneExists(t))
}

// An unreadable record blocks a start, but is no evidence for closing a pane already started.
func TestHealthRecovery_should_ActOnlyOnWhatItCanRead_When_TheRecordIsUnreadable(t *testing.T) {
	t.Parallel()
	for name, duringStart := range map[string]bool{"before_start": false, "during_start": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRetireFixture(t)
			repo := session.NewTestEntRepository(t)
			storage, err := session.NewStorageWithRepository(repo)
			require.NoError(t, err)
			require.NoError(t, storage.AddInstance(f.live))
			checker := NewSessionHealthChecker(storage)
			breakStorage := func() { require.NoError(t, repo.Close()) }
			if duringStart {
				checker.beforeStart = breakStorage
			} else {
				breakStorage()
			}
			loaded := f.copyOfLive(t)
			require.NoError(t, f.live.KillSession())
			t.Cleanup(func() { _ = loaded.KillSession() })

			checker.checkInstances([]*instance.Instance{loaded})
			results := checker.checkInstances([]*instance.Instance{loaded})

			require.Len(t, results, 1)
			assert.Equal(t, duringStart, results[0].RecoverySuccess, "actions: %v", results[0].Actions)
			assert.Equal(t, duringStart, f.paneExists(t))
		})
	}
}
