package tmux

import (
	"errors"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/tstapler/stapler-squad/session/lifecycle"
)

// A Start on the actor re-arms the exit report while the callback is still waiting on that actor.
func TestResetExitOnce_should_Rearm_When_TheCallbackIsStillRunning(t *testing.T) {
	t.Parallel()
	s := &TmuxSession{cmdExec: paneProbe("")}
	calls := 0
	s.SetOnExitCallback(func(string) {
		calls++
		s.ResetExitOnce()
	})

	s.reportExit("first")
	s.reportExit("second")

	assert.Equal(t, 2, calls)
}

// A detach is ignored, and the same handle still reports the exit that follows.
func TestReportExit_should_StayArmed_When_ThePaneWasStillRunning(t *testing.T) {
	t.Parallel()
	s := &TmuxSession{cmdExec: paneProbe("0\n")}
	var reasons []string
	s.SetOnExitCallback(func(r string) { reasons = append(reasons, r) })

	s.reportExit("detached")
	s.cmdExec = paneProbe("")
	s.reportExit("closed")

	assert.Equal(t, []string{"closed"}, reasons)
}

func paneProbe(out string) MockCmdExec {
	return MockCmdExec{OutputFunc: func(*exec.Cmd) ([]byte, error) { return []byte(out), nil }}
}

func TestPaneStillRunning_should_AskTheRemoteHost_When_TheRunnerIsRemote(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"session exists":   {nil, true},
		"host unreachable": {errors.New("dial: timeout"), true},
		"session gone":     {exitedError{}, false},
	} {
		runner := &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return nil, tc.err }}
		s := &TmuxSession{runner: runner, cmdExec: localForbidden(t)}

		assert.Equal(t, tc.want, s.paneStillRunning(), name)
	}
}

type exitedError struct{}

func (exitedError) Error() string { return "exit status 1" }
func (exitedError) ExitCode() int { return 1 }

func TestEndControlModeGenerationV2_should_StayArmed_When_ThePaneWasStillRunning(t *testing.T) {
	t.Parallel()
	s := &TmuxSession{cmdExec: paneProbe("0\n")}
	calls := 0
	s.SetOnExitCallback(func(string) { calls++ })
	span := noop.Span{}

	s.endControlModeGenerationV2(span, lifecycle.ReasonUnknown, "detached")
	s.cmdExec = paneProbe("")
	s.endControlModeGenerationV2(span, lifecycle.ReasonUnknown, "closed")

	assert.Equal(t, 1, calls)
}
