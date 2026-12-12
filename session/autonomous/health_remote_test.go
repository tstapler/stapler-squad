package autonomous

// A remote session is health-checked through its own host. These tests give the session a tmux
// object whose local executor fails the test if it is ever used, so a local tmux cold start (the
// symptom recorded in direct-remote-smoke.md) cannot pass unnoticed.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/creack/pty"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

type hostExit struct{ status int }

func (e hostExit) Error() string   { return fmt.Sprintf("Process exited with status %d", e.status) }
func (e hostExit) ExitStatus() int { return e.status }

// scriptedHost is a remote runner whose answers the test scripts.
type scriptedHost struct {
	mu    sync.Mutex
	cmds  []string
	reply func(cmd string) ([]byte, error)
}

func (h *scriptedHost) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	h.mu.Lock()
	h.cmds = append(h.cmds, cmd)
	h.mu.Unlock()
	return h.reply(cmd)
}

func (h *scriptedHost) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("scriptedHost: Start not scripted")
}

func (h *scriptedHost) IsRemote() bool { return true }

func (h *scriptedHost) ran(sub string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, c := range h.cmds {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

type noPty struct{}

func (noPty) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("not used")
}

func newRemoteActive(t *testing.T, host *scriptedHost) *instance.Instance {
	t.Helper()
	inst := instance.NewWithData(fields.Data{Title: "remote-health", Path: "/srv/work/repo", Status: domain.Active, Program: "claude"})
	inst.ExecutionTarget = proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev-1"}, host, noPty{})
	forbidden := func(cmd *exec.Cmd) {
		t.Errorf("local tmux executor ran %v; a remote session must never reach local tmux", cmd.Args)
	}
	local := tmux.MockCmdExec{
		RunFunc:            func(cmd *exec.Cmd) error { forbidden(cmd); return nil },
		OutputFunc:         func(cmd *exec.Cmd) ([]byte, error) { forbidden(cmd); return nil, nil },
		CombinedOutputFunc: func(cmd *exec.Cmd) ([]byte, error) { forbidden(cmd); return nil, nil },
	}
	inst.SetProcessManagerForTest(procbackend.NewTmuxBackend(&procbackend.TmuxProcessManager{}))
	inst.SetTmuxSession(tmux.NewTmuxSessionWithDeps("remote-health", "sleep 300", tmux.MakePtyFactory(), local, tmux.WithCommandRunner(host)))
	return inst
}

func TestHealthCheck_ShouldNotRecoverOrTouchLocalTmux_WhenRemoteHostIsUnreachable(t *testing.T) {
	t.Parallel()
	host := &scriptedHost{reply: func(string) ([]byte, error) { return nil, errors.New("ssh: connection lost") }}
	inst := newRemoteActive(t, host)
	checker := NewSessionHealthChecker(nil)

	for range failureThreshold + 1 {
		result := checker.checkSingleSession(inst, nil)

		assert.False(t, result.RecoveryAttempted, "an unreachable host must not start a recovery: %+v", result)
		assert.Empty(t, result.Issues, "unreachable is unknown state, not a missing session")
	}
	assert.False(t, host.ran("new-session"), "nothing may be created on a host that could not be asked")
}

func TestHealthCheck_ShouldRecreateOnTheRemoteHostAndNeverLocally_WhenHostSaysSessionIsMissing(t *testing.T) {
	t.Parallel()
	host := &scriptedHost{}
	host.reply = func(cmd string) ([]byte, error) {
		created := host.ran("new-session")
		switch {
		case strings.Contains(cmd, "has-session") && !created:
			return nil, hostExit{1}
		case strings.Contains(cmd, "list-sessions") && created:
			return []byte("staplersquad_remote-health\n"), nil
		case strings.Contains(cmd, "list-sessions"):
			return nil, hostExit{1}
		}
		return nil, nil
	}
	inst := newRemoteActive(t, host)
	checker := NewSessionHealthChecker(nil)

	var recovery HealthCheckResult
	for range failureThreshold {
		if res := checker.checkSingleSession(inst, nil); res.RecoveryAttempted {
			recovery = res
		}
	}

	require.True(t, recovery.RecoveryAttempted, "a host that answered 'no such session' must still trigger the debounced recovery")
	assert.True(t, recovery.RecoverySuccess, "recovery must succeed through the remote runner: %+v", recovery)
	assert.True(t, host.ran("new-session"), "the session must be recreated through the remote runner")
}

func TestHealthCheck_ShouldProbeARemoteSessionOnce_WhenHostIsHealthy(t *testing.T) {
	t.Parallel()
	host := &scriptedHost{}
	host.reply = func(cmd string) ([]byte, error) {
		if strings.Contains(cmd, "list-sessions") {
			return []byte("staplersquad_remote-health\n"), nil
		}
		return nil, nil
	}
	inst := newRemoteActive(t, host)
	checker := NewSessionHealthChecker(nil)

	// A batch entry keeps the pane-dead lookup off the local tmux this test forbids.
	checker.checkSingleSession(inst, map[string]tmux.PaneDeadStatus{inst.GetTmuxSessionName(): {}})

	host.mu.Lock()
	defer host.mu.Unlock()
	existence := 0
	for _, c := range host.cmds {
		if strings.Contains(c, "has-session") || strings.Contains(c, "list-sessions") {
			existence++
		}
	}
	assert.Equal(t, 1, existence, "one existence round trip per remote session per cycle, got %v", host.cmds)
}

// A probe error that is not ErrRemoteUnreachable (here: the session has no remote runner) must read
// as unknown state, not fall through to a second, local TmuxAlive round trip.
func TestHealthCheck_ShouldTreatUnexpectedProbeErrorAsUnreachable_When_RemoteProbeFails(t *testing.T) {
	t.Parallel()
	host := &scriptedHost{reply: func(string) ([]byte, error) { return nil, nil }}
	inst := newRemoteActive(t, host)
	forbidden := func(cmd *exec.Cmd) {
		t.Errorf("local tmux executor ran %v; a failed remote probe must not fall back to local tmux", cmd.Args)
	}
	local := tmux.MockCmdExec{
		RunFunc:            func(cmd *exec.Cmd) error { forbidden(cmd); return nil },
		OutputFunc:         func(cmd *exec.Cmd) ([]byte, error) { forbidden(cmd); return nil, nil },
		CombinedOutputFunc: func(cmd *exec.Cmd) ([]byte, error) { forbidden(cmd); return nil, nil },
	}
	inst.SetTmuxSession(tmux.NewTmuxSessionWithDeps("remote-health", "sleep 300", tmux.MakePtyFactory(), local))
	checker := NewSessionHealthChecker(nil)

	got := checker.tmuxLiveness(inst)

	assert.Equal(t, livenessUnreachable, got)
}
