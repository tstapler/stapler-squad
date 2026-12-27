package instance

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/cdp"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/display"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/driverrun"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/restartguard"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/vnc"
)

type callLog struct {
	mu    sync.Mutex
	calls []string
}

func (l *callLog) add(call string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.calls = append(l.calls, call)
}

func (l *callLog) all() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.calls)
}

type loggingVNC struct {
	vnc.VNCProcessManager
	log     *callLog
	changed func(vnc.VNCState)
}

func (f *loggingVNC) SetStateChangeCallback(fn func(vnc.VNCState)) { f.changed = fn }
func (f *loggingVNC) StartDisplay(context.Context) error           { f.log.add("vnc.StartDisplay"); return nil }
func (f *loggingVNC) StartServer(context.Context) error            { f.log.add("vnc.StartServer"); return nil }
func (f *loggingVNC) Stop()                                        { f.log.add("vnc.Stop") }
func (f *loggingVNC) DisplayNumber() int                           { return 7 }
func (f *loggingVNC) DisplayEnv() string                           { return "DISPLAY=:7" }

type loggingCDP struct {
	cdp.CDPStreamManager
	log     *callLog
	changed func(cdp.CDPState)
}

func (f *loggingCDP) SetStateChangeCallback(fn func(cdp.CDPState)) { f.changed = fn }
func (f *loggingCDP) Allocate() error                              { f.log.add("cdp.Allocate"); return nil }
func (f *loggingCDP) Start(context.Context) error                  { f.log.add("cdp.Start"); return nil }
func (f *loggingCDP) Stop()                                        { f.log.add("cdp.Stop") }
func (f *loggingCDP) Port() int                                    { return 9222 }
func (f *loggingCDP) WrapperDir() string                           { return "/wrappers" }

type loggingPM struct {
	*startPathProcessManager
	log *callLog
}

func (p loggingPM) AppendLaunchEnv(env ...string) {
	for _, e := range env {
		if len(e) > 5 && e[:5] == "PATH=" {
			e = "PATH"
		}
		p.log.add("env " + e)
	}
}

func (p loggingPM) Start(dir string) error {
	p.log.add("pm.Start")
	return p.startPathProcessManager.Start(dir)
}

func (p loggingPM) KillSession() error { return nil }

type displayFixture struct {
	inst *Instance
	pm   loggingPM
	vnc  *loggingVNC
	cdp  *loggingCDP
	log  *callLog
}

func newDisplayFixture(t *testing.T) displayFixture {
	t.Helper()
	log := &callLog{}
	f := displayFixture{
		pm:  loggingPM{startPathProcessManager: newStartPathProcessManager(t), log: log},
		vnc: &loggingVNC{log: log},
		cdp: &loggingCDP{log: log},
		log: log,
	}
	f.inst = func() *Instance {
		built := NewWithData(fields.Data{
			Title:       "display-wiring",
			Program:     "sleep 300",
			Path:        t.TempDir(),
			Status:      domain.Creating,
			SessionType: domain.SessionTypeDirectory,
			Permissions: domain.GetManagedPermissions(),
		})
		built.processManager = f.pm
		return built
	}()
	f.inst.displayState = display.NewState(f.vnc, f.cdp)
	return f
}

var coldStartCalls = []string{
	"vnc.StartDisplay", "cdp.Allocate",
	"env DISPLAY=:7", "env CDP_PORT=9222", "env PATH",
	"pm.Start",
	"vnc.StartServer", "cdp.Start",
}

func TestStart_should_AllocateDisplaysBeforeSpawn_When_FirstTimeSetup(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)

	require.NoError(t, f.inst.Start(true))

	assert.Equal(t, coldStartCalls, f.log.all())
}

func TestStart_should_AllocateDisplaysBeforeSpawn_When_ColdRestore(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)

	require.NoError(t, f.inst.Start(false))

	assert.Equal(t, coldStartCalls, f.log.all())
}

func TestStart_should_ReattachDisplaysWithoutSpawn_When_HotRestore(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	f.pm.alive = true

	require.NoError(t, f.inst.Start(false))

	assert.Equal(t, []string{"vnc.StartDisplay", "cdp.Allocate", "vnc.StartServer", "cdp.Start"}, f.log.all())
}

func TestStart_should_StopDisplays_When_RestoreSpawnFails(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	f.pm.startErr = errors.New("spawn refused")

	require.Error(t, f.inst.Start(false))

	calls := f.log.all()
	assert.Equal(t, []string{"vnc.Stop", "cdp.Stop"}, calls[len(calls)-2:])
}

func TestDestroy_should_StopDisplaysAndRefuseNewDriver_When_Started(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	require.NoError(t, f.inst.Start(false))
	before := len(f.log.all())

	require.NoError(t, f.inst.Destroy())

	assert.Equal(t, []string{"vnc.Stop", "cdp.Stop"}, f.log.all()[before:])
	_, err := f.inst.Driver().Begin()
	assert.ErrorIs(t, err, driverrun.ErrDestroyed)
}

// Session creation can still be about to start a driver when an unstarted session is deleted.
func TestDestroy_should_RefuseNewDriver_When_NeverStarted(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "never-started"})

	require.NoError(t, inst.Destroy())

	_, err := inst.Driver().Begin()
	assert.ErrorIs(t, err, driverrun.ErrDestroyed)
}

func TestDisplayStateChange_should_NotifyStatusListener_When_ManagerReportsIt(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	require.NoError(t, f.inst.Start(false))
	var reasons []string
	f.inst.SetStatusChangeCallback(func(status detection.DetectedStatus, reason string) {
		assert.Equal(t, detection.StatusIdle, status)
		reasons = append(reasons, reason)
	})

	f.vnc.changed(vnc.VNCState{})
	f.cdp.changed(cdp.CDPState{})

	assert.Equal(t, []string{"vnc_state_changed", "cdp_state_changed"}, reasons)
}

func TestComponentHosts_should_ReadThisInstance_When_Asked(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: "host-title", UUID: "host-uuid"})

	assert.Equal(t, "host-uuid", displayHost{inst}.StableID())
	assert.Equal(t, "host-title", displayHost{inst}.Title())
	assert.Equal(t, "host-title", driverHost{inst}.Title())
	assert.Equal(t, StopJoinTimeout, driverHost{inst}.JoinTimeout())
}

func TestNewInstance_should_InstallNoopDisplayManagers_When_Constructed(t *testing.T) {
	t.Parallel()
	inst, err := NewInstance(InstanceOptions{Title: "noop-managers", Path: t.TempDir(), Program: "sleep 300"})
	require.NoError(t, err)

	assert.NotNil(t, inst.Display().VNCManager())
	assert.NotNil(t, inst.Display().CDPManager())
}

// Every failed attempt has to be recorded, or the breaker never trips.
func TestStart_should_TripRestartGuard_When_SpawnKeepsFailing(t *testing.T) {
	t.Parallel()
	f := newDisplayFixture(t)
	f.pm.startErr = errors.New("spawn refused")
	for range restartguard.Threshold {
		require.Error(t, f.inst.Start(false))
	}

	err := f.inst.Start(false)

	require.ErrorContains(t, err, "crash loop")
	assert.EqualValues(t, restartguard.Threshold, f.pm.starts.Load())
}

func TestGoal_should_ReadWhatThisInstanceCached_When_Set(t *testing.T) {
	t.Parallel()
	inst, other := NewWithData(fields.Data{Title: "a"}), NewWithData(fields.Data{Title: "b"})

	inst.Goal().SetCached(&sessiongoal.SessionGoalData{Goal: "mine"})

	require.NotNil(t, inst.Goal().Get())
	assert.Equal(t, "mine", inst.Goal().Get().Goal)
	assert.Nil(t, other.Goal().Get())
}
