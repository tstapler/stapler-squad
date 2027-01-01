package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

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
	probe := newDriverlessProbe(func(string) *instance.Instance { return inst })
	recent := time.Now().Add(-10 * time.Minute)
	inst.SetLastMeaningfulOutput(recent)
	_, driverless := probe("any")
	assert.False(t, driverless, "recent output")

	silentSince := time.Now().Add(-time.Hour)
	inst.SetLastMeaningfulOutput(silentSince)
	lastOutput, driverless := probe("any")
	assert.True(t, driverless, "silent for an hour with no driver")
	assert.WithinDuration(t, silentSince, lastOutput, time.Second)

	_, driverless = newDriverlessProbe(func(string) *instance.Instance { return nil })("any")
	assert.False(t, driverless, "not live in this process")
}
