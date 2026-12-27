package session

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
)

func TestHotRestoreIfLive_Outcomes(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for _, tc := range []struct {
		name       string
		status     domain.Status
		archivedAt *time.Time
		live       bool
		want       instance.HotRestoreOutcome
		wantProbe  bool
		wantStatus domain.Status
	}{
		{"failed live", domain.Failed, nil, true, instance.HotRestoreCleared, true, domain.Active},
		{"permanently failed live", domain.PermanentlyFailed, nil, true, instance.HotRestoreCleared, true, domain.Active},
		{"stopped live", domain.Stopped, nil, true, instance.HotRestoreCleared, true, domain.Active},
		{"permanently failed dead", domain.PermanentlyFailed, nil, false, instance.HotRestoreNotLive, true, domain.PermanentlyFailed},
		{"failed dead", domain.Failed, nil, false, instance.HotRestoreNotLive, true, domain.Failed},
		{"archived live", domain.PermanentlyFailed, &now, true, instance.HotRestoreArchived, false, domain.PermanentlyFailed},
		{"active", domain.Active, nil, true, instance.HotRestoreNotTerminal, false, domain.Active},
		{"paused", domain.Paused, nil, true, instance.HotRestoreNotTerminal, false, domain.Paused},
		{"crashed", domain.Crashed, nil, true, instance.HotRestoreNotTerminal, false, domain.Crashed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inst := (instance.NewWithData(fields.Data{
				Title:      "t",
				Status:     tc.status,
				ArchivedAt: tc.archivedAt,
			})).WithProcessManagerForTest(&procbackendtest.FakeLivenessProcessManager{Alive: tc.live})
			probed := false
			got, err := instance.HotRestoreIfLive(inst, func() bool {
				probed = true
				return tc.live
			})
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.wantProbe, probed)
			assert.Equal(t, tc.wantStatus, inst.GetLifecycleStatus())
		})
	}
}

// failingAttachPM models a live pane whose hot attach (RestoreWithWorkDir) fails.
// Close is what kill-session does on the tmux backend.
type failingAttachPM struct {
	procbackendtest.FakeLivenessProcessManager
	closeCalls atomic.Int32
}

func (m *failingAttachPM) HasSession() bool { return true }
func (m *failingAttachPM) Close() error     { m.closeCalls.Add(1); return nil }
func (m *failingAttachPM) RestoreWithWorkDir(string) error {
	return errors.New("attach refused")
}

// releasingFailingAttachPM adds the tymux backend's AdoptedSessionReleaser.
type releasingFailingAttachPM struct {
	failingAttachPM
	released atomic.Int32
}

func (m *releasingFailingAttachPM) ReleaseAdoptedSession() bool { m.released.Add(1); return true }

func TestHotRestoreIfLive_FailedAttachNeverKillsTheLiveSession(t *testing.T) {
	t.Parallel()
	t.Run("tmux-like backend without a releaser", func(t *testing.T) {
		t.Parallel()
		pm := &failingAttachPM{FakeLivenessProcessManager: procbackendtest.FakeLivenessProcessManager{Alive: true}}
		inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.PermanentlyFailed})).WithProcessManagerForTest(pm)
		got, err := instance.HotRestoreIfLive(inst, func() bool { return true })
		require.Error(t, err)
		assert.Equal(t, instance.HotRestoreError, got)
		assert.Zero(t, pm.closeCalls.Load(), "failed hot attach must not kill the pre-existing session")
		assert.Equal(t, domain.PermanentlyFailed, inst.GetLifecycleStatus())
	})
	t.Run("tymux-like backend with a releaser", func(t *testing.T) {
		t.Parallel()
		pm := &releasingFailingAttachPM{failingAttachPM: failingAttachPM{FakeLivenessProcessManager: procbackendtest.FakeLivenessProcessManager{Alive: true}}}
		inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.Failed})).WithProcessManagerForTest(pm)
		_, err := instance.HotRestoreIfLive(inst, func() bool { return true })
		require.Error(t, err)
		assert.Zero(t, pm.closeCalls.Load(), "failed hot attach must not kill the pre-existing pane")
		assert.EqualValues(t, 1, pm.released.Load(), "the adopted pane is released")
		assert.Equal(t, domain.Failed, inst.GetLifecycleStatus())
	})
}

func TestHotRestoreIfLive_ConcurrentCallsAttachOnce(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	var restores atomic.Int32
	pm := &procbackendtest.FakeLivenessProcessManager{Alive: true, RestoreRelease: release, OnRestore: func() { restores.Add(1) }}
	inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.Failed})).WithProcessManagerForTest(pm)

	var wg sync.WaitGroup
	outcomes := make(chan instance.HotRestoreOutcome, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, _ := instance.HotRestoreIfLive(inst, func() bool { return true })
			outcomes <- got
		}()
	}
	// The loser blocks on hotRestoreMu until the winner finishes its attach.
	require.Eventually(t, func() bool { return restores.Load() == 0 && inst.RetryInFlightForTest() }, time.Second, time.Millisecond)
	close(release)
	wg.Wait()
	close(outcomes)

	counts := map[instance.HotRestoreOutcome]int{}
	for o := range outcomes {
		counts[o]++
	}
	assert.Equal(t, 1, counts[instance.HotRestoreCleared])
	assert.Equal(t, 1, counts[instance.HotRestoreNotTerminal])
	assert.EqualValues(t, 1, restores.Load(), "RestoreWithWorkDir runs once")
}

func TestHotRestoreIfLive_FailedAttachRestoresStartedFlag(t *testing.T) {
	t.Parallel()
	pm := &failingAttachPM{FakeLivenessProcessManager: procbackendtest.FakeLivenessProcessManager{Alive: true}}
	inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.PermanentlyFailed})).WithProcessManagerForTest(pm)
	inst.MarkStarted() // a runtime failure: the session had started
	_, err := instance.HotRestoreIfLive(inst, func() bool { return true })
	require.Error(t, err)
	assert.True(t, inst.Started(), "rollback must restore started or Destroy would leak the pane and worktree")
	assert.Equal(t, domain.PermanentlyFailed, inst.GetLifecycleStatus())
}

func TestHotRestoreIfLive_ClearedDropsPendingRetryState(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.Failed})).WithProcessManagerForTest(&procbackendtest.FakeLivenessProcessManager{Alive: true})
	inst.MutateForTest(func(i *instance.Instance) {
		i.NextRetryAt = time.Now().Add(time.Hour)
		i.RetryAttempt = 2
		i.LastFailureReason = "boom"
	})
	require.True(t, inst.IsRetryPending())

	got, err := instance.HotRestoreIfLive(inst, func() bool { return true })
	require.NoError(t, err)
	require.Equal(t, instance.HotRestoreCleared, got)
	assert.False(t, inst.IsRetryPending(), "a pending retry would later Restart the healthy pane")
	pending, _ := inst.RetryPendingElapsed(time.Now().Add(2 * time.Hour))
	assert.False(t, pending)
	assert.Zero(t, inst.RetryAttempt)
}

// closeCountingPM is a dead backing process that records any launch/kill attempt.
type closeCountingPM struct {
	procbackendtest.FakeLivenessProcessManager
	starts, closes atomic.Int32
}

func (m *closeCountingPM) Start(string) error { m.starts.Add(1); return nil }
func (m *closeCountingPM) Close() error       { m.closes.Add(1); return nil }

func TestHotRestoreIfLive_NeverColdLaunchesWhenProcessDiedAfterProbe(t *testing.T) {
	t.Parallel()
	pm := &closeCountingPM{FakeLivenessProcessManager: procbackendtest.FakeLivenessProcessManager{Alive: false}}
	inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.Failed})).WithProcessManagerForTest(pm)
	got, err := instance.HotRestoreIfLive(inst, func() bool { return true })
	require.Error(t, err)
	assert.Equal(t, instance.HotRestoreError, got)
	assert.Zero(t, pm.starts.Load(), "hot attach must not launch a new process")
	assert.Equal(t, domain.Failed, inst.GetLifecycleStatus())
}

type panickingAttachPM struct {
	procbackendtest.FakeLivenessProcessManager
}

func (m *panickingAttachPM) RestoreWithWorkDir(string) error { panic("attach exploded") }

func TestStartHotAttach_ClearsFlagWhenStartPanics(t *testing.T) {
	t.Parallel()
	inst := (instance.NewWithData(fields.Data{Title: "t", Status: domain.Creating})).WithProcessManagerForTest(&panickingAttachPM{procbackendtest.FakeLivenessProcessManager{Alive: true}})
	assert.Panics(t, func() { _ = inst.StartHotAttachForTest() })
	assert.False(t, inst.HotAttachingForTest(), "a panic must not leave the release-only flag stuck")
}
