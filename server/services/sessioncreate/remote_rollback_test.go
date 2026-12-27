package sessioncreate

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/creack/pty"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

type recordingRunner struct {
	mu    sync.Mutex
	calls []string
}

func (r *recordingRunner) Run(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	joined := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, joined)
	if strings.Contains(joined, "list-sessions") {
		return []byte("staplersquad_rollback-me\n"), nil // the session is live on the host
	}
	return nil, nil
}

func (r *recordingRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("recordingRunner: Start not used")
}

func (r *recordingRunner) IsRemote() bool { return true }

type noPtys struct{}

func (noPtys) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("noPtys: not used")
}

// A create that fails after the remote tmux session came up has no instance to tear it down, so
// the handler must kill it on the host itself.
func TestRollbackRemoteTmux_should_KillTheRemoteSession_When_CreateFailsAfterItCameUp(t *testing.T) {
	t.Parallel()
	runner := &recordingRunner{}
	target := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev-1"}, runner, noPtys{})

	New(Deps{}).rollbackRemoteTmux(target, "rollback-me", "claude")

	runner.mu.Lock()
	defer runner.mu.Unlock()
	var killed bool
	for _, c := range runner.calls {
		if strings.Contains(c, "kill-session") && strings.Contains(c, "rollback-me") {
			killed = true
		}
	}
	if !killed {
		t.Fatalf("expected a remote tmux kill-session for the failed create, got calls %q", runner.calls)
	}
}

func TestRollbackRemoteTmux_should_DoNothing_When_TargetIsLocal(t *testing.T) {
	t.Parallel()
	New(Deps{}).rollbackRemoteTmux(nil, "local", "claude") // must not panic
}

type exitErr struct{}

func (exitErr) Error() string { return "exit status 1" }
func (exitErr) ExitCode() int { return 1 }

// sessionHostRunner answers has-session from a flag and accepts every other command.
type sessionHostRunner struct{ sessionExists bool }

func (r sessionHostRunner) Run(_ context.Context, _ string, name string, args ...string) ([]byte, error) {
	if strings.Contains(name+" "+strings.Join(args, " "), "has-session") && !r.sessionExists {
		return nil, exitErr{}
	}
	return nil, nil
}

func (sessionHostRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}
func (sessionHostRunner) IsRemote() bool { return true }

// A pre-existing remote session is reused, not created: a later failure of this request must not
// kill what it did not start.
func TestEnsureRemoteTmux_should_ReportCreated_Only_When_SessionDidNotExist(t *testing.T) {
	t.Parallel()
	for _, existed := range []bool{true, false} {
		h := New(Deps{})
		sess := h.newRemoteTmuxSession("reuse-me", "claude", sessionHostRunner{sessionExists: existed})

		created, err := ensureRemoteTmux(context.Background(), sess, "/work")

		if err != nil {
			t.Fatalf("existed=%v: %v", existed, err)
		}
		if created == existed {
			t.Fatalf("existed=%v but created=%v", existed, created)
		}
	}
}
