package server

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/autonomysvc"
	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/pisession"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tagging"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// coldRestoredWorkSession is a backlog work session as boot leaves it after a --resume relaunch.
func coldRestoredWorkSession(t *testing.T) *instance.Instance {
	t.Helper()
	inst := instance.NewStartedInstanceForTest(t, t.Name(), nil).
		WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "6fa83fed-52ab-4d8f-89c9-5f8a9a82b5f9"})
	inst.MutateForTest(func(i *instance.Instance) { i.Tags = []string{tagging.TagBacklogWork} })
	instance.SetStatusForTest(t, inst, domain.Active, nil)
	inst.MarkRelaunchedForTest()
	return inst
}

func TestBootResumeDrivers_ShouldStartADriver_OnlyForAColdRestoredWorkSession(t *testing.T) {
	t.Parallel()
	archived := time.Now()
	cases := []struct {
		name    string
		mutate  func(t *testing.T, inst *instance.Instance)
		running bool
	}{
		{name: "cold-restored work session", mutate: func(*testing.T, *instance.Instance) {}, running: true},
		{name: "no prior conversation", mutate: func(_ *testing.T, i *instance.Instance) {
			i.WithClaudeSessionForTest(&domain.ClaudeSessionData{}).PublishSnapshotForTest()
		}},
		{name: "not a work session", mutate: func(_ *testing.T, i *instance.Instance) {
			i.MutateForTest(func(i *instance.Instance) { i.Tags = nil })
			i.PublishSnapshotForTest()
		}},
		{name: "archived", mutate: func(t *testing.T, i *instance.Instance) {
			instance.SetStatusForTest(t, i, domain.Active, &archived)
		}},
		{name: "stopped", mutate: func(t *testing.T, i *instance.Instance) {
			instance.SetStatusForTest(t, i, domain.Stopped, nil)
		}},
		{name: "permanently failed", mutate: func(t *testing.T, i *instance.Instance) {
			instance.SetStatusForTest(t, i, domain.PermanentlyFailed, nil)
		}},
		{name: "not started", mutate: func(_ *testing.T, i *instance.Instance) { i.SetStartedForTest(false) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inst := coldRestoredWorkSession(t)
			tc.mutate(t, inst)
			t.Cleanup(func() {
				inst.Driver().Stop()
				inst.Driver().Join()
			})

			bootAndReadopt(t, inst, func(string) bool { return true }, allowGate)

			assert.Equal(t, tc.running, inst.Driver().Running())
		})
	}
}

func TestBootResumeDrivers_ShouldNotPrompt_WhenTheItemHasNoWorkForTheAgent(t *testing.T) {
	t.Parallel()
	inst := coldRestoredWorkSession(t)

	bootAndReadopt(t, inst, func(string) bool { return false }, allowGate)

	assert.False(t, inst.Driver().Running())
}

// A session whose tmux pane survived the restart was never interrupted, so it gets no prompt.
func TestBootResumeDrivers_ShouldLeaveAHotRestoredWorkSessionAlone(t *testing.T) {
	t.Parallel()
	inst := instance.NewStartedInstanceForTest(t, t.Name(), nil).
		WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "c"})
	inst.MutateForTest(func(i *instance.Instance) { i.Tags = []string{tagging.TagBacklogWork} })
	instance.SetStatusForTest(t, inst, domain.Active, nil)

	bootAndReadopt(t, inst, func(string) bool { return true }, allowGate)

	assert.False(t, inst.Driver().Running())
}

func TestNewDriverlessProbe_ShouldReportOnlyALongSilentSessionWithNoDriver(t *testing.T) {
	t.Parallel()
	inst := coldRestoredWorkSession(t)
	noRun := func(string) bool { return false }
	probe := newDriverlessProbe(func(string) *instance.Instance { return inst }, noRun)
	recent := time.Now().Add(-10 * time.Minute)
	inst.SetLastMeaningfulOutput(recent)
	_, driverless := probe("any")
	assert.False(t, driverless, "recent output")

	silentSince := time.Now().Add(-time.Hour)
	inst.SetLastMeaningfulOutput(silentSince)
	lastOutput, driverless := probe("any")
	assert.True(t, driverless, "silent for an hour with no driver")
	assert.WithinDuration(t, silentSince, lastOutput, time.Second)

	_, driverless = newDriverlessProbe(func(string) *instance.Instance { return nil }, noRun)("any")
	assert.False(t, driverless, "not live in this process")
}

func TestNewDriverlessProbe_ShouldNotReportASilentSessionWithAnUnfinishedAutonomousRun(t *testing.T) {
	t.Parallel()
	inst := coldRestoredWorkSession(t)
	inst.SetLastMeaningfulOutput(time.Now().Add(-time.Hour))
	autonomy := autonomysvc.NewAutonomousOrchestrationService(nil, events.NewEventBus(1))
	probe := newDriverlessProbe(func(string) *instance.Instance { return inst }, autonomy.HasUnfinishedRun)
	title := inst.Snapshot().Title

	autonomy.RegisterDriver(title, autonomous.NewAutonomousDriver(inst, nil, "goal", 1))
	_, driverless := probe("any")
	assert.False(t, driverless, "autonomous run registered")

	autonomy.StopDriverForSession(title)
	_, driverless = probe("any")
	assert.True(t, driverless, "autonomous run gone")
}

func allowGate() (bool, string) { return true, "" }

// bootAndReadopt runs boot's two continuation steps; a nil gate stays unwired.
func bootAndReadopt(t *testing.T, inst *instance.Instance, awaits func(string) bool, gate func() (bool, string)) {
	t.Helper()
	autonomy := autonomysvc.NewAutonomousOrchestrationService(nil, events.NewEventBus(1))
	if gate != nil {
		autonomy.SetReadoptionGate(gate)
	}
	instances := []*instance.Instance{inst}
	autonomy.SetReadoptionFallback(continuationFallback(bootResumeDrivers(instances), awaits))
	require.False(t, inst.Driver().Running(), "continued before the re-adoption pass")
	autonomy.ReadoptDrivers(instances)
}

func TestBootResumeDrivers_ShouldNotPrompt_WhileTheQuotaGateDeniesOrIsUnwired(t *testing.T) {
	t.Parallel()
	for name, gate := range map[string]func() (bool, string){
		"denies":  func() (bool, string) { return false, "quota_paused" },
		"unwired": nil,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inst := coldRestoredWorkSession(t)
			t.Cleanup(func() {
				inst.Driver().Stop()
				inst.Driver().Join()
			})

			bootAndReadopt(t, inst, func(string) bool { return true }, gate)

			assert.False(t, inst.Driver().Running())
		})
	}
}

// typedPane is an idle Claude pane that records what is typed into it.
type typedPane struct {
	proccontract.ProcessManager
	mu     sync.Mutex
	typed  strings.Builder
	screen string // empty means idlePromptScreen
}

func (p *typedPane) show(screen string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.screen = screen
}

func (p *typedPane) current() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.screen == "" {
		return idlePromptScreen
	}
	return p.screen
}

func (p *typedPane) record(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.typed.WriteString(s)
}

func (p *typedPane) text() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.typed.String()
}

const idlePromptScreen = "> "

func (p *typedPane) SendKeys(k string) (int, error)     { p.record(k); return len(k), nil }
func (p *typedPane) SendPromptWithEnter(s string) error { p.record(s); return nil }
func (p *typedPane) SendInputViaControlMode(_ context.Context, b []byte) error {
	p.record(string(b))
	return nil
}
func (p *typedPane) TapEnter() error                        { return nil }
func (p *typedPane) IsAlive() bool                          { return true }
func (p *typedPane) HasSession() bool                       { return true }
func (p *typedPane) HasLiveSessionNoCache() bool            { return true }
func (p *typedPane) CapturePaneContent() (string, error)    { return p.current(), nil }
func (p *typedPane) CapturePaneContentRaw() (string, error) { return p.current(), nil }
func (p *typedPane) CapturePaneContentWithOptions(_, _ string) (string, error) {
	return idlePromptScreen, nil
}
func (p *typedPane) CaptureViewport(int) (string, error)  { return idlePromptScreen, nil }
func (p *typedPane) GetCursorPosition() (int, int, error) { return 0, 0, nil }
func (p *typedPane) GetPaneDimensions() (int, int, error) { return 80, 24, nil }

func (p *typedPane) GetPTY() (*os.File, error)                   { return nil, nil } //nolint:nilnil
func (p *typedPane) GetPanePID() (int32, error)                  { return 0, nil }
func (p *typedPane) GetCurrentWorkingDirectory() (string, error) { return "/tmp", nil }
func (p *typedPane) GetSessionIdentifier() string                { return "typed-pane" }
func (p *typedPane) HasUpdated() (bool, bool, string)            { return false, false, idlePromptScreen }
func (p *typedPane) HasMeaningfulContent(string) bool            { return true }
func (p *typedPane) FilterBanners(c string) (string, int)        { return c, 0 }
func (p *typedPane) StartControlMode() error                     { return nil }
func (p *typedPane) StopControlMode() error                      { return nil }
func (p *typedPane) SubscribeToControlModeUpdates() (string, chan []byte) {
	return "", nil
}
func (p *typedPane) UnsubscribeFromControlModeUpdates(string) {}
func (p *typedPane) Close() error                             { return nil }

// idleWorkSession is coldRestoredWorkSession with a pane the driver can read and type into.
func idleWorkSession(t *testing.T) (*instance.Instance, *typedPane) {
	t.Helper()
	pane := &typedPane{}
	inst := coldRestoredWorkSession(t)
	inst.SetProcessManagerForTest(pane)
	source := pisession.NewPiStatusSource(inst.Title, nil)
	source.SetStatusForTest(detection.StatusIdle)
	manager := statusmgr.NewInstanceStatusManager()
	manager.RegisterPiStatusSource(inst.Title, source)
	inst.SetStatusManager(manager)
	t.Cleanup(func() {
		inst.Driver().Stop()
		inst.Driver().Join()
	})
	return inst, pane
}

// A plain StartSessionDriver runs too but types nothing, so the typed text is what is checked.
func TestBootResumeDrivers_ShouldTypeTheContinuationPrompt_IntoAColdRestoredWorkSession(t *testing.T) {
	t.Parallel()
	inst, pane := idleWorkSession(t)
	prompt := instance.BuildContinuationPrompt(inst)

	bootAndReadopt(t, inst, func(string) bool { return true }, allowGate)

	wait.RequireEventually(t, func() bool { return strings.Contains(pane.text(), prompt) },
		20*time.Second, 20*time.Millisecond, "continuation prompt never typed")
}

func TestBootResumeDrivers_ShouldLeaveExactlyOneDriver_ForAnAutonomousSessionBeingReadopted(t *testing.T) {
	t.Parallel()
	awaits := func(string) bool { return true }
	for _, adopted := range []bool{true, false} {
		t.Run(fmt.Sprintf("adopted=%t", adopted), func(t *testing.T) {
			t.Parallel()
			inst, _ := idleWorkSession(t)
			inst.MutateForTest(func(i *instance.Instance) { i.AutonomousMode = true })
			inst.PublishSnapshotForTest()
			autonomy := autonomysvc.NewAutonomousOrchestrationService(nil, events.NewEventBus(1))
			autonomy.SetReadoptionEnabled(func() bool { return true })
			if adopted {
				autonomy.RegisterDriver(inst.Snapshot().Title, autonomous.NewAutonomousDriver(inst, nil, "goal", 1))
			}

			autonomy.SetReadoptionGate(allowGate)
			deferred := bootResumeDrivers([]*instance.Instance{inst})
			require.False(t, inst.Driver().Running(), "continued before re-adoption decided")
			autonomy.SetReadoptionFallback(continuationFallback(deferred, awaits))
			autonomy.ReadoptDrivers([]*instance.Instance{inst})

			// Not adopted here because there is no headless pool.
			assert.Equal(t, !adopted, inst.Driver().Running())
		})
	}
}

func TestNewDriverlessProbe_ShouldNotReportASessionWaitingOnAPerson(t *testing.T) {
	t.Parallel()
	inst, pane := idleWorkSession(t)
	inst.SetDialogGate(func() bool { return true })
	inst.SetLastMeaningfulOutput(time.Now().Add(-time.Hour))
	probe := newDriverlessProbe(func(string) *instance.Instance { return inst }, func(string) bool { return false })
	_, driverless := probe("any")
	require.True(t, driverless, "idle prompt")

	pane.show(" Do you want to proceed?\n \u276f 1. Yes\n   2. No\n\n Esc to cancel\n")
	_, driverless = probe("any")
	assert.False(t, driverless, "a dialog is waiting")
}
