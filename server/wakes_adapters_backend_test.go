package server

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
)

const nonTmuxIdleCapture = "some output\n" +
	"────────────────────────────────────────\n" +
	"❯ \n" +
	"────────────────────────────────────────\n" +
	"  ? for shortcuts\n"

// nonTmuxPane is a live pane with no tmux session behind it.
type nonTmuxPane struct {
	proccontract.ProcessManager
	sent    []string
	pending bool
}

func (p *nonTmuxPane) GetSessionIdentifier() string         { return "ffce9ceb-176d-4a06-8bc6-4a6a3d93babe" }
func (p *nonTmuxPane) HasSession() bool                     { return true }
func (p *nonTmuxPane) IsAlive() bool                        { return true }
func (p *nonTmuxPane) HasMeaningfulContent(string) bool     { return false }
func (p *nonTmuxPane) FilterBanners(c string) (string, int) { return c, 0 }
func (p *nonTmuxPane) CapturePaneContent() (string, error)  { return nonTmuxIdleCapture, nil }
func (p *nonTmuxPane) SendKeys(k string) (int, error) {
	p.sent = append(p.sent, k)
	p.pending = true
	return len(k), nil
}
func (p *nonTmuxPane) HasUpdated() (bool, bool, string) {
	updated := p.pending
	p.pending = false
	return updated, false, ""
}

func TestWakeDelivery_should_Submit_When_BackendIsNotTmux(t *testing.T) {
	t.Parallel()
	pm := &nonTmuxPane{}
	inst := instance.NewStartedInstanceForTest(t, "wake-non-tmux", pm)
	inst.UUID = uuid.NewString()
	instance.FinishInstanceForTest(inst)
	text := wakes.WakeMarkerPrefix + " check the PR"

	outcome, err := wakes.WriteIfIdle(context.Background(), instancePane{inst: inst}, text)

	require.NoError(t, err)
	assert.Equal(t, wakes.WriteDelivered, outcome)
	require.NotEmpty(t, pm.sent)
	assert.Equal(t, text, pm.sent[0])
}
