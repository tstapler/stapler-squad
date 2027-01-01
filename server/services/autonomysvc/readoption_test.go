package autonomysvc

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
)

type readoptEnv struct {
	f       *charFixture
	started []string
}

func newReadoptEnv(t *testing.T, title string, flagOn bool) *readoptEnv {
	t.Helper()
	f := newUnlinkedCharFixtureWithStatus(t, title, domain.Active)
	f.svc.SetReadoptionEnabled(func() bool { return flagOn })
	f.inst.SetStartedForTest(true)
	instance.SetStatusForTest(t, f.inst, domain.Active, nil)
	env := &readoptEnv{f: f}
	f.svc.readoptLive = func(*instance.Instance) bool { return true }
	f.svc.readoptStart = func(i *instance.Instance) bool {
		env.started = append(env.started, i.Snapshot().Title)
		return true
	}
	return env
}

func (e *readoptEnv) run() ReadoptionResult {
	return e.f.svc.ReadoptDrivers([]*instance.Instance{e.f.inst})
}

func TestReadoptDrivers_should_OnlyLog_When_FlagOff(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-off", false)
	res := e.run()
	assert.Empty(t, e.started)
	assert.Zero(t, res.Adopted)
	assert.Zero(t, res.Cleared)
	assert.True(t, e.f.inst.Snapshot().Autonomous.AutonomousMode, "a dry run must leave the mode alone")
}

func TestReadoptDrivers_should_EndModeAndNotStart_When_SessionIsArchived(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-archived", true)
	now := time.Now()
	instance.SetStatusForTest(t, e.f.inst, domain.Active, &now)

	res := e.run()
	assert.Empty(t, e.started, "an archived session must never be revived")
	assert.Equal(t, 1, res.Cleared)
	assert.False(t, e.f.inst.Snapshot().Autonomous.AutonomousMode)
}

func TestReadoptDrivers_should_EndMode_When_SessionIsNotLive(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-paused", true)
	instance.SetStatusForTest(t, e.f.inst, domain.Paused, nil)

	res := e.run()
	assert.Empty(t, e.started)
	assert.Equal(t, 1, res.Cleared)
	assert.False(t, e.f.inst.Snapshot().Autonomous.AutonomousMode)
}

func TestReadoptDrivers_should_DeferAndKeepMode_When_GateDenies(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-gate", true)
	e.f.svc.SetReadoptionGate(func() (bool, string) { return false, "quota_paused" })

	res := e.run()
	assert.Empty(t, e.started)
	assert.Equal(t, 1, res.Skipped["gate_quota_paused"])
	assert.True(t, e.f.inst.Snapshot().Autonomous.AutonomousMode)
}

func TestReadoptDrivers_should_StartOnce_When_RunTwice(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-adopt", true)
	e.f.svc.readoptStart = func(i *instance.Instance) bool {
		e.started = append(e.started, i.Snapshot().Title)
		e.f.svc.RegisterDriver(i.Snapshot().Title, autonomous.NewAutonomousDriver(i, nil, "", 1))
		return true
	}

	first := e.run()
	second := e.run()
	require.Equal(t, 1, first.Adopted)
	assert.Equal(t, []string{"ro-adopt"}, e.started, "the second pass must not start another driver")
	assert.Zero(t, second.Adopted)
	assert.Equal(t, 1, second.Skipped["already_running"])
}

func TestReadoptDriversWithRetry_should_KeepModeAndAdoptLater_When_SessionIsOnlySlowToStart(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-slow", true)
	var live, starts atomic.Int32
	e.f.svc.readoptRetryAfter = 30 * time.Millisecond
	e.f.svc.readoptLive = func(*instance.Instance) bool { return live.Load() == 1 }
	e.f.svc.readoptStart = func(*instance.Instance) bool { starts.Add(1); return true }

	res := e.f.svc.ReadoptDriversWithRetry(context.Background(), []*instance.Instance{e.f.inst})
	assert.Equal(t, 1, res.Skipped["not_live_retry"])
	assert.True(t, e.f.inst.Snapshot().Autonomous.AutonomousMode, "a transient not-live must not end the mode")

	live.Store(1)
	require.Eventually(t, func() bool { return starts.Load() == 1 }, 3*time.Second, 10*time.Millisecond)
}

func TestReadoptDriversWithRetry_should_EndMode_When_SessionIsStillNotLiveAfterRetry(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-dead-retry", true)
	e.f.svc.readoptRetryAfter = 30 * time.Millisecond
	e.f.svc.readoptLive = func(*instance.Instance) bool { return false }

	e.f.svc.ReadoptDriversWithRetry(context.Background(), []*instance.Instance{e.f.inst})
	require.Eventually(t, func() bool { return !e.f.inst.Snapshot().Autonomous.AutonomousMode }, 3*time.Second, 10*time.Millisecond)
}

func TestReadoptDriversWithRetry_should_StartNothing_When_ContextIsCancelledBeforeTheRetry(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-shutdown", true)
	var live, starts atomic.Int32
	e.f.svc.readoptRetryAfter = 40 * time.Millisecond
	e.f.svc.readoptLive = func(*instance.Instance) bool { return live.Load() == 1 }
	e.f.svc.readoptStart = func(*instance.Instance) bool { starts.Add(1); return true }
	ctx, cancel := context.WithCancel(context.Background())

	e.f.svc.ReadoptDriversWithRetry(ctx, []*instance.Instance{e.f.inst})
	cancel() // the server is stopping
	live.Store(1)

	require.Never(t, func() bool { return starts.Load() > 0 }, 300*time.Millisecond, 10*time.Millisecond,
		"a cancelled boot context must not start drivers from the delayed retry")
	assert.True(t, e.f.inst.Snapshot().Autonomous.AutonomousMode, "nor end the mode")
}

// When the timer and the cancellation are both ready, select may pick either; the helper
// must still report "cancelled". Many rounds make a missing re-check fail.
func TestSleepUnlessDone_should_ReportCancelled_When_TimerAndContextAreBothReady(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for i := 0; i < 500; i++ {
		if sleepUnlessDone(ctx, 0) {
			t.Fatalf("round %d: sleepUnlessDone reported live for a cancelled context", i)
		}
	}
	assert.True(t, sleepUnlessDone(context.Background(), time.Millisecond))
}

func TestWaitReadoptionGate_should_ReturnAtOnce_When_ContextIsCancelled(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-gatecancel", true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	assert.False(t, e.f.svc.WaitReadoptionGate(ctx, 30*time.Second))
	assert.Less(t, time.Since(start), time.Second)
}

func TestWaitReadoptionGate_should_ReportWhetherTheGateWasWired(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-gatewait", true)
	assert.False(t, e.f.svc.WaitReadoptionGate(context.Background(), 20*time.Millisecond))
	e.f.svc.SetReadoptionGate(func() (bool, string) { return true, "" })
	assert.True(t, e.f.svc.WaitReadoptionGate(context.Background(), time.Second))
}

func TestReadoptDrivers_should_EndMode_When_RecordSaysActiveButPaneIsDead(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "ro-deadpane", true)
	e.f.svc.readoptLive = nil // the real probe: this instance has no running backend

	res := e.run()
	assert.Empty(t, e.started)
	assert.Equal(t, 1, res.Cleared)
	assert.False(t, e.f.inst.Snapshot().Autonomous.AutonomousMode)
}

func TestReadoptDrivers_should_NotAdopt_When_SessionIsOneShotOrHidden(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{"backlog:triage", "backlog:review", "backlog:diagnose"} {
		t.Run(tag, func(t *testing.T) {
			t.Parallel()
			e := newReadoptEnv(t, "ro-oneshot-"+tag, true)
			e.f.inst.AddTag(tag)

			res := e.run()
			assert.Empty(t, e.started)
			assert.Equal(t, 1, res.Cleared)
		})
	}
	t.Run("hidden", func(t *testing.T) {
		t.Parallel()
		e := newReadoptEnv(t, "ro-hidden", true)
		instance.SetHiddenForTest(t, e.f.inst, true)

		res := e.run()
		assert.Empty(t, e.started)
		assert.Equal(t, 1, res.Cleared)
	})
}

func TestReadoptDrivers_should_CallTheFallback_OnlyForASessionLeftUndriven(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		flagOn  bool
		prepare func(e *readoptEnv)
		want    int
	}{
		{name: "adopted", flagOn: true, prepare: func(*readoptEnv) {}},
		{name: "already driven", flagOn: true, prepare: func(e *readoptEnv) {
			e.f.svc.RegisterDriver(e.f.inst.Snapshot().Title, autonomous.NewAutonomousDriver(e.f.inst, nil, "", 1))
		}},
		{name: "flag off", prepare: func(*readoptEnv) {}, want: 1},
		{name: "gate unwired", flagOn: true, prepare: func(e *readoptEnv) {
			e.f.svc.readoptionGate = nil
			e.f.svc.readoptStart = func(*instance.Instance) bool { return false }
		}},
		{name: "flag off and gate denies", prepare: func(e *readoptEnv) {
			e.f.svc.SetReadoptionGate(func() (bool, string) { return false, "quota_paused" })
		}},
		{name: "gate denies", flagOn: true, prepare: func(e *readoptEnv) {
			e.f.svc.SetReadoptionGate(func() (bool, string) { return false, "quota_paused" })
		}},
		{name: "start fails", flagOn: true, want: 1, prepare: func(e *readoptEnv) {
			e.f.svc.readoptStart = func(*instance.Instance) bool { return false }
		}},
		{name: "never live", flagOn: true, want: 1, prepare: func(e *readoptEnv) {
			e.f.svc.readoptLive = func(*instance.Instance) bool { return false }
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := newReadoptEnv(t, "fallback-"+strings.ReplaceAll(tc.name, " ", "-"), tc.flagOn)
			e.f.svc.SetReadoptionGate(func() (bool, string) { return true, "" })
			tc.prepare(e)
			calls := 0
			e.f.svc.SetReadoptionFallback(func(*instance.Instance) { calls++ })

			e.run()

			assert.Equal(t, tc.want, calls)
		})
	}
}

// A session that may only be slow to start is not handed to the fallback before the retry.
func TestReadopt_should_NotCallTheFallback_When_TheSessionWillBeRetried(t *testing.T) {
	t.Parallel()
	e := newReadoptEnv(t, "fallback-retry", true)
	e.f.svc.readoptLive = func(*instance.Instance) bool { return false }
	calls := 0
	e.f.svc.SetReadoptionFallback(func(*instance.Instance) { calls++ })

	_, retry := e.f.svc.readopt([]*instance.Instance{e.f.inst}, false)

	assert.Len(t, retry, 1)
	assert.Zero(t, calls)
}
