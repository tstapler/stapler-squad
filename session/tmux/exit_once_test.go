package tmux

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A Start on the actor re-arms the exit report while the callback is still waiting on that actor.
func TestResetExitOnce_should_Rearm_When_TheCallbackIsStillRunning(t *testing.T) {
	t.Parallel()
	s := &TmuxSession{}
	calls := 0
	s.SetOnExitCallback(func(string) {
		calls++
		s.ResetExitOnce()
	})

	s.reportExit("first")
	s.reportExit("second")

	assert.Equal(t, 2, calls)
}
