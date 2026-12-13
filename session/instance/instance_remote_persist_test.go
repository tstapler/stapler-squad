package instance

import (
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// recordingRemoteRunner stands in for a dialed remote: it is remote, answers every command with
// out, and remembers what it was asked to run.
type recordingRemoteRunner struct {
	mu    sync.Mutex
	calls []string
	out   string
}

func (r *recordingRemoteRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, name)
	return []byte(r.out), nil
}

func (r *recordingRemoteRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}

func (r *recordingRemoteRunner) IsRemote() bool { return true }

func (r *recordingRemoteRunner) called() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

type stubTransport struct{ runner tmux.CommandRunner }

type nopPty struct{}

func (nopPty) StartPty(context.Context, *pty.Winsize, string, string, ...string) (tmux.PtySession, error) {
	return nil, errors.New("not used")
}

func (s stubTransport) Runner() tmux.CommandRunner { return s.runner }
func (stubTransport) Pty() tmux.RemotePtyFactory   { return nopPty{} }

func remoteRecord(t *testing.T, name string, status domain.Status) domain.InstanceData {
	t.Helper()
	now := time.Now()
	inst := NewWithData(fields.Data{Title: "remote-sess", Path: "/srv/work/repo", Status: status, CreatedAt: now, UpdatedAt: now, Program: "claude"})
	inst.ExecutionTarget = proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: name}, &recordingRemoteRunner{}, stubTransport{}.Pty())
	return inst.ToInstanceData()
}

// A record reloaded from storage used to come back with LocalTarget, so every liveness, restore
// and cleanup step for a remote session ran against this machine's tmux and filesystem.
func TestInstanceFromData_should_RestoreRemoteTarget_When_RecordNamesARemote(t *testing.T) {
	t.Parallel()
	data := remoteRecord(t, "dev-1", domain.Paused)
	require.Equal(t, "dev-1", data.RemoteName, "ToInstanceData must persist the remote the session runs on")
	runner := &recordingRemoteRunner{}

	restored, err := instanceFromDataWith(data, true, func(name string) (proccontract.RemoteTransport, error) {
		assert.Equal(t, "dev-1", name)
		return stubTransport{runner: runner}, nil
	})

	require.NoError(t, err)
	assert.True(t, restored.IsRemote(), "a restored remote session must keep a remote target")
	remote, ok := restored.GetExecutionTarget().(proccontract.RemoteExecutionTarget)
	require.True(t, ok, "target is %T", restored.GetExecutionTarget())
	assert.Equal(t, "dev-1", remote.Target().Name)
	_, err = remote.Runner().Run(context.Background(), "", "tmux", "has-session")
	require.NoError(t, err)
	assert.Equal(t, []string{"tmux"}, runner.called(), "commands must reach the resolved remote runner")
	assert.Equal(t, "dev-1", restored.ToInstanceData().RemoteName, "the name must survive a second save")
}

// A transport that cannot be found must fail the command, never run it locally, and must not
// drop the remote name from the next save.
func TestInstanceFromData_should_FailRemoteCommandsAndKeepName_When_TransportUnavailable(t *testing.T) {
	t.Parallel()
	data := remoteRecord(t, "dev-1", domain.Paused)

	restored, err := instanceFromDataWith(data, true, func(string) (proccontract.RemoteTransport, error) {
		return nil, errors.New("keychain locked")
	})

	require.NoError(t, err)
	require.True(t, restored.IsRemote())
	_, runErr := restored.GetExecutionTarget().Runner().Run(context.Background(), "", "true")
	require.ErrorContains(t, runErr, "keychain locked")
	assert.Equal(t, "dev-1", restored.ToInstanceData().RemoteName)
}

// The cleanup chain of a remote session runs git over SSH, each step bounded at 30s, so the 5s
// wait that suits a local teardown reports a healthy remote teardown as timed out.
func TestDestroyChainTimeoutFor_should_WaitLongerForRemoteSessions(t *testing.T) {
	t.Parallel()
	remote := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "dev-1"}, &recordingRemoteRunner{}, stubTransport{}.Pty())

	assert.Equal(t, destroyChainTimeout, destroyChainTimeoutFor(proccontract.LocalTarget{}))
	assert.Equal(t, remoteDestroyChainTimeout, destroyChainTimeoutFor(remote))
	assert.Greater(t, remoteDestroyChainTimeout, 30*time.Second, "must outlast one remote git step")
}

func TestInstanceFromData_should_StayLocal_When_RecordHasNoRemote(t *testing.T) {
	t.Parallel()
	now := time.Now()
	local := NewWithData(fields.Data{Title: "local-sess", Path: "/tmp/x", Status: domain.Paused, CreatedAt: now, UpdatedAt: now, Program: "claude"})

	restored, err := instanceFromDataWith(local.ToInstanceData(), true, func(string) (proccontract.RemoteTransport, error) {
		t.Error("a local record must not consult the remote resolver")
		return nil, errors.New("unexpected")
	})

	require.NoError(t, err)
	assert.False(t, restored.IsRemote())
	assert.Empty(t, restored.ToInstanceData().RemoteName)
}
