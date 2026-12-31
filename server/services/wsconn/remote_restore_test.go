package wsconn

import (
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// fakeRemoteHost answers the tmux and test commands a remote session issues. Its one session
// exists only after new-session ran, and the work directory exists only here, never locally.
type fakeRemoteHost struct {
	mu      sync.Mutex
	workDir string
	created bool
	cmds    []string
}

// exitStatusError is what a real remote runner returns when the command ran and exited non-zero:
// the host answered, as opposed to a transport failure, which carries no exit status.
type exitStatusError struct{ code int }

func (e exitStatusError) Error() string   { return "exit status " + strconv.Itoa(e.code) }
func (e exitStatusError) ExitStatus() int { return e.code }

func (h *fakeRemoteHost) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cmds = append(h.cmds, cmd)
	switch {
	case strings.Contains(cmd, "new-session"):
		h.created = true
		return nil, nil
	case strings.Contains(cmd, "has-session"):
		if h.created {
			return nil, nil
		}
		return nil, exitStatusError{code: 1}
	case strings.Contains(cmd, "list-sessions"):
		if h.created {
			return []byte("present\n"), nil
		}
		return []byte("\n"), nil
	case strings.HasPrefix(cmd, "test -d "+h.workDir):
		return nil, nil
	}
	return nil, errors.New("unexpected remote command: " + cmd)
}

func (h *fakeRemoteHost) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}

func (h *fakeRemoteHost) IsRemote() bool { return true }

type fakeRemoteTransport struct{ host *fakeRemoteHost }

func (f fakeRemoteTransport) Runner() tmux.CommandRunner { return f.host }
func (fakeRemoteTransport) Pty() tmux.RemotePtyFactory   { return nil }

// A remote session whose tmux session is gone must be recreated on its host and then served; it
// used to fail on a local directory check, or be reported dead for lacking a local PTY.
func TestEnsureHubBackendAlive_should_RestoreOnRemoteHost_When_RemoteSessionMissing(t *testing.T) {
	t.Parallel()
	const remoteDir = "/only/on/the/remote/host"
	host := &fakeRemoteHost{workDir: remoteDir}
	target := proccontract.NewLazyRemoteExecutionTarget("dev-1", func(string) (proccontract.RemoteTransport, error) {
		return fakeRemoteTransport{host: host}, nil
	})
	inst, err := instance.NewInstance(instance.InstanceOptions{Title: "remote-restore", Path: remoteDir, ExecutionTarget: target})
	require.NoError(t, err)
	snap := inst.Snapshot()
	sess := tmux.NewTmuxSessionWithDeps(snap.Title, "true", tmux.MakePtyFactory(), nil, tmux.WithCommandRunner(target.Runner()))
	inst.SetTmuxSession(sess)
	h := NewConnectRPCWebSocketHandler(nil, nil, nil)

	alive, restoreErr := h.ensureHubBackendAlive(inst, "sess")

	require.NoError(t, restoreErr)
	assert.True(t, alive, "a restored remote session is alive without a local PTY")
	assert.True(t, host.created, "the tmux session must be recreated on the remote host")
}

// The client stops retrying on this code alone, so a retired session must carry it.
func TestEndStreamErrorCode_should_BeAborted_When_TheSessionIsRetired(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "aborted", endStreamErrorCode(handleTmuxRestoreFailure(nil, instance.ErrSessionRetired)))
}
