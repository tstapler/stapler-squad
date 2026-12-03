package instance

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tymux"
)

// exitedPM is a process manager whose pane has exited: the live capture fails
// fast, the way TymuxBackend does for a DEAD snapshot.
type exitedPM struct {
	proccontract.ProcessManager
	screen string
}

func (p exitedPM) CapturePaneContent() (string, error) {
	return "", &tymux.PaneExitedError{Screen: p.screen}
}

func TestInstance_Preview_ShouldStillShowTheFinalGrid_WhenThePaneHasExited(t *testing.T) {
	inst := NewWithData(fields.Data{Title: "exited-preview", Status: domain.Active})
	inst.started().Store(true)
	inst.processManager = exitedPM{screen: "last output"}

	content, err := inst.Preview()

	require.NoError(t, err)
	assert.Equal(t, "last output", content)
}

func TestInstance_CapturePaneContent_ShouldFailWithPaneExited_ButFinalVariantReturnsTheGrid(t *testing.T) {
	inst := NewWithData(fields.Data{Title: "exited-capture", Status: domain.Active})
	inst.started().Store(true)
	inst.processManager = exitedPM{screen: "last output"}

	_, err := inst.CapturePaneContent()
	require.ErrorIs(t, err, tymux.ErrPaneExited)

	final, err := inst.Terminal().CapturePaneContentFinal()
	require.NoError(t, err)
	assert.Equal(t, "last output", final)
}

func TestInstance_CapturePaneContentPriority_ShouldReturnTheFinalGrid_WhenThePaneHasExited(t *testing.T) {
	inst := NewWithData(fields.Data{Title: "exited-priority", Status: domain.Active})
	inst.started().Store(true)
	inst.processManager = exitedPM{screen: "last output"}

	got, err := inst.Terminal().CapturePaneContentPriority()

	require.NoError(t, err)
	assert.Equal(t, "last output", got)
}

// scrollExitedPM is exitedPM that also accepts the forwarded scroll keystroke.
type scrollExitedPM struct{ exitedPM }

func (scrollExitedPM) SendInputViaControlMode(context.Context, []byte) error { return nil }

func TestForwardScroll_ShouldSettleOnTheFinalGrid_WhenThePaneHasExited(t *testing.T) {
	inst := newForwardScrollTestInstance(t, &fakeScrollForwardProcessManager{})
	inst.processManager = scrollExitedPM{exitedPM{screen: "last output"}}

	outcome, _, content, err := inst.Scroll().ForwardScroll(context.Background(), 1, nil)

	require.NoError(t, err)
	assert.Equal(t, sessionv1.ScrollForwardOutcome_DELIVERED, outcome)
	assert.Equal(t, "last output", string(content))
}
