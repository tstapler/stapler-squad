package daemon

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/writelease"
)

type gateStub struct{ err error }

func (g gateStub) CheckFreeformWrite() error { return g.err }

func TestAutoAccept_should_NotPressEnter_When_ADialogMayBeWaiting(t *testing.T) {
	t.Parallel()
	taps := 0
	autoAccept(gateStub{writelease.ErrDialogPending}, func() { taps++ })
	assert.Zero(t, taps)

	autoAccept(gateStub{}, func() { taps++ })
	assert.Equal(t, 1, taps, "the gate is off or the pane is clear")
}
