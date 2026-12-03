package instance

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

func TestScrollHost_should_ReadEachValueFromTheInstance(t *testing.T) {
	t.Parallel()
	fakePM := &fakeScrollForwardProcessManager{captureSeq: []string{"screen"}, scrollbackContent: "history"}
	inst := newForwardScrollTestInstance(t, fakePM)
	host := scrollHost{inst}

	assert.Equal(t, "claude", host.Program())
	assert.Equal(t, t.Name(), host.Title())
	assert.True(t, host.AltScreenActive())
	status, active := host.DetectedStatusInfo()
	assert.Equal(t, detection.StatusIdle, status)
	assert.True(t, active)

	require.NoError(t, host.SendInputViaControlMode(context.Background(), []byte("k")))
	assert.Equal(t, [][]byte{[]byte("k")}, fakePM.sentSequences())
	screen, err := host.CapturePaneContentPriority()
	require.NoError(t, err)
	assert.Equal(t, "screen", screen)
	history, err := host.GetScrollbackHistory("-5", "-1")
	require.NoError(t, err)
	assert.Equal(t, "history", history)
	assert.Equal(t, []string{"-5,-1"}, fakePM.scrollbackCalls)
}

func TestScrollHost_should_ReportNoController_When_NoStatusManagerIsSet(t *testing.T) {
	t.Parallel()
	inst := NewWithData(fields.Data{Title: t.Name(), Program: "claude", AltScreenActive: true})

	_, active := scrollHost{inst}.DetectedStatusInfo()

	assert.False(t, active)
}

// A forward through the real status manager must reach the pane: this fails if Instance.Scroll()
// is wired to another instance's state or to a host that reports nothing.
func TestScroll_should_ForwardThroughTheInstanceHost(t *testing.T) {
	t.Parallel()
	fakePM := &fakeScrollForwardProcessManager{captureSeq: []string{"settled", "settled"}}
	inst := newForwardScrollTestInstance(t, fakePM)

	ok, _, _ := inst.Scroll().AppScrollGate(1)
	require.True(t, ok)
	_, _, content, err := inst.Scroll().ForwardScroll(context.Background(), 1, nil)

	require.NoError(t, err)
	assert.Equal(t, "settled", string(content))
	assert.Len(t, fakePM.sentSequences(), 1)

	// The lease and the last capture live in the instance's own State across Scroll() views.
	outcome, _, _, err := inst.Scroll().ForwardScroll(context.Background(), 1, nil)
	require.NoError(t, err)
	assert.Equal(t, sessionv1.ScrollForwardOutcome_AT_TOP, outcome)
}
