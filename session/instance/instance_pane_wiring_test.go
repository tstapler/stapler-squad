package instance

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/claudectl/claudectltest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

type meaningfulPM struct{ hotRestorablePM }

func (meaningfulPM) HasMeaningfulContent(string) bool           { return true }
func (meaningfulPM) FilterBanners(content string) (string, int) { return content, 0 }
func (meaningfulPM) HasUpdated() (updated, hasPrompt bool, content string) {
	return true, false, "fresh"
}

func TestPaneHost_should_ReadEachValueFromTheInstance(t *testing.T) {
	t.Parallel()
	pm := meaningfulPM{}
	inst := &Instance{Title: "the-title", UUID: "the-uuid", AutoYes: true, Status: domain.Paused}
	inst.processManager = pm
	inst.started.Store(true)
	host := paneHost{inst}

	assert.Equal(t, proccontract.ProcessManager(pm), host.Manager())
	assert.Equal(t, proccontract.ProcessManager(pm), host.WiredManager())
	assert.True(t, host.Started())
	assert.Equal(t, domain.Paused, host.Gate())
	assert.Equal(t, "the-title", host.Title())
	assert.Equal(t, "the-uuid", host.UUID())
	assert.True(t, host.AutoYes())
	assert.Equal(t, "the-uuid", host.Snapshot().UUID)
	assert.Equal(t, proccontract.LocalTarget{}, host.ExecutionTarget())

	inst.started.Store(false)
	assert.False(t, host.Started())

	plain := &Instance{Title: "plain"}
	assert.False(t, paneHost{plain}.AutoYes())
}

func TestPaneHost_should_WaitForTheRestartSwap_When_ProbingTheManager(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "probe"}
	inst.processManager = meaningfulPM{}
	inst.pmMu.Lock()
	got := make(chan proccontract.ProcessManager, 1)
	go func() { got <- paneHost{inst}.WiredManager() }()

	select {
	case <-got:
		t.Fatal("the probe read the manager while a restart held pmMu")
	case <-time.After(50 * time.Millisecond):
	}
	inst.pmMu.Unlock()

	assert.NotNil(t, <-got)
}

func TestPaneHost_should_LeaveAnUnwiredManagerNil_When_OnlyProbed(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "bare"}
	host := paneHost{inst}

	assert.Nil(t, host.WiredManager(), "a capability probe must not build a backend")
	assert.Nil(t, inst.processManager)
	assert.NotNil(t, host.Manager(), "Manager builds the default backend")
}

func TestPaneHost_should_ReturnTheControllerTail_When_AControllerExists(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "controlled"}
	host := paneHost{inst}
	_, ok := host.RecentOutput(64)
	assert.False(t, ok)

	ctrl, _ := claudectltest.NewController("0123456789")
	inst.SetControllerForTest(ctrl)

	data, ok := host.RecentOutput(4)
	require.True(t, ok)
	assert.Equal(t, "6789", string(data))
}

func TestPaneHost_should_RecordOutputAndAltScreenOnTheInstance(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "recording", Status: domain.Active}
	inst.processManager = meaningfulPM{}
	inst.started.Store(true)
	FinishInstanceConstruction(inst)
	host := paneHost{inst}

	host.SetAltScreenActiveBootstrap(true)
	assert.True(t, inst.GetAltScreenActive())
	assert.True(t, inst.GetAltScreenBootstrapped())

	before := time.Now()
	host.RecordOutput("fresh")
	assert.Eventually(t, func() bool { return !inst.Snapshot().LastMeaningfulOutput.Before(before) }, time.Second, time.Millisecond)
}

func TestHasUpdated_should_RecordTimestamps_When_TheForwarderSeesNewContent(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "forwarded", Status: domain.Active}
	inst.processManager = meaningfulPM{}
	inst.started.Store(true)
	FinishInstanceConstruction(inst)

	updated, _ := inst.HasUpdated()

	assert.True(t, updated)
	assert.False(t, inst.Snapshot().LastMeaningfulOutput.IsZero())
}
