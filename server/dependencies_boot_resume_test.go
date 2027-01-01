package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/autonomysvc"
	"github.com/tstapler/stapler-squad/session/autonomous"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/tagging"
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

			bootResumeDrivers([]*instance.Instance{inst}, func(string) bool { return true })

			assert.Equal(t, tc.running, inst.Driver().Running())
		})
	}
}

func TestBootResumeDrivers_ShouldNotPrompt_WhenTheItemHasNoWorkForTheAgent(t *testing.T) {
	t.Parallel()
	inst := coldRestoredWorkSession(t)

	bootResumeDrivers([]*instance.Instance{inst}, func(string) bool { return false })

	assert.False(t, inst.Driver().Running())
}

// A session whose tmux pane survived the restart was never interrupted, so it gets no prompt.
func TestBootResumeDrivers_ShouldLeaveAHotRestoredWorkSessionAlone(t *testing.T) {
	t.Parallel()
	inst := instance.NewStartedInstanceForTest(t, t.Name(), nil).
		WithClaudeSessionForTest(&domain.ClaudeSessionData{ConversationUUID: "c"})
	inst.MutateForTest(func(i *instance.Instance) { i.Tags = []string{tagging.TagBacklogWork} })
	instance.SetStatusForTest(t, inst, domain.Active, nil)

	bootResumeDrivers([]*instance.Instance{inst}, func(string) bool { return true })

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
