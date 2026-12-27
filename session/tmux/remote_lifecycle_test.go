package tmux

// Liveness, kill and restore of a session whose runner is remote must go through that runner. The
// local cmdExec lists this machine's tmux sessions, so a remote session looked dead, was
// "restored" against a working directory that exists only on the remote host, and was never
// killed on teardown.

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedRemoteRunner is a remote runner that records every command and answers through reply.
type scriptedRemoteRunner struct {
	mu    sync.Mutex
	cmds  []string
	reply func(cmd string) ([]byte, error)
}

func (r *scriptedRemoteRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	r.mu.Lock()
	r.cmds = append(r.cmds, cmd)
	r.mu.Unlock()
	return r.reply(cmd)
}

func (r *scriptedRemoteRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("scriptedRemoteRunner: Start not scripted")
}

func (r *scriptedRemoteRunner) IsRemote() bool { return true }

func (r *scriptedRemoteRunner) ran(sub string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.cmds {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

// localForbidden fails the test if the local executor is ever used.
func localForbidden(t *testing.T) MockCmdExec {
	t.Helper()
	fail := func(cmd *exec.Cmd) { t.Errorf("local executor ran %v; a remote session must use its runner", cmd.Args) }
	return MockCmdExec{
		RunFunc:            func(cmd *exec.Cmd) error { fail(cmd); return nil },
		OutputFunc:         func(cmd *exec.Cmd) ([]byte, error) { fail(cmd); return nil, nil },
		CombinedOutputFunc: func(cmd *exec.Cmd) ([]byte, error) { fail(cmd); return nil, nil },
	}
}

func newRemoteSession(t *testing.T, name string, runner *scriptedRemoteRunner) *TmuxSession {
	t.Helper()
	return NewTmuxSessionWithDeps(name, "sleep 300", MakePtyFactory(), localForbidden(t), WithCommandRunner(runner))
}

func TestDoesSessionExist_should_ListSessionsThroughRunner_When_RunnerIsRemote(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{}
	sess := newRemoteSession(t, "rl-exists", runner)
	runner.reply = func(cmd string) ([]byte, error) {
		if strings.Contains(cmd, "list-sessions") {
			return []byte("unrelated\n" + sess.sanitizedName + "\n"), nil
		}
		return nil, errors.New("unexpected command " + cmd)
	}

	assert.True(t, sess.DoesSessionExistNoCache(), "the session is listed by the remote tmux")
	assert.True(t, sess.DoesSessionExist())
	assert.True(t, runner.ran("list-sessions"))
}

func TestDoesSessionExist_should_ReportMissing_When_RemoteListsOtherSessions(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{reply: func(string) ([]byte, error) { return []byte("someone-else\n"), nil }}
	sess := newRemoteSession(t, "rl-missing", runner)

	assert.False(t, sess.DoesSessionExistNoCache())
}

func TestClose_should_KillSessionThroughRunner_When_RunnerIsRemote(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{}
	sess := newRemoteSession(t, "rl-close", runner)
	killed := false
	runner.reply = func(cmd string) ([]byte, error) {
		switch {
		case strings.Contains(cmd, "kill-session"):
			killed = true
			return nil, nil
		case strings.Contains(cmd, "has-session"):
			if killed {
				return nil, exitStatusError{1}
			}
			return nil, nil
		case strings.Contains(cmd, "list-sessions"):
			if killed {
				return []byte("\n"), nil
			}
			return []byte(sess.sanitizedName + "\n"), nil
		}
		return nil, errors.New("unexpected command " + cmd)
	}

	require.NoError(t, sess.Close())

	assert.True(t, runner.ran("kill-session"), "teardown must kill the remote tmux session")
	assert.True(t, runner.ran(sess.sanitizedName))
}

func TestRestoreWithWorkDir_should_RecreateOnRemoteHost_When_SessionMissing(t *testing.T) {
	t.Parallel()
	const remoteOnlyDir = "/definitely/only/on/the/remote/host"
	runner := &scriptedRemoteRunner{}
	sess := newRemoteSession(t, "rl-restore", runner)
	created := false
	runner.reply = func(cmd string) ([]byte, error) {
		switch {
		case strings.Contains(cmd, "new-session"):
			created = true
			return nil, nil
		case strings.Contains(cmd, "has-session"):
			if created {
				return nil, nil
			}
			return nil, exitStatusError{1} // the host answered: no such session
		case strings.Contains(cmd, "list-sessions"):
			if created {
				return []byte(sess.sanitizedName + "\n"), nil
			}
			return []byte("\n"), nil
		case strings.HasPrefix(cmd, "test -d "+remoteOnlyDir):
			return nil, nil
		}
		return nil, errors.New("unexpected command " + cmd)
	}

	err := sess.RestoreWithWorkDir(remoteOnlyDir)

	require.NoError(t, err, "a remote path that does not exist locally must not fail the restore")
	assert.True(t, created, "the session must be recreated on the remote host")
	assert.True(t, runner.ran("test -d "+remoteOnlyDir), "the directory is checked on the remote host")
}

func TestClose_should_ReportRemoteUnreachable_When_HostDoesNotAnswer(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{}
	sess := newRemoteSession(t, "rl-close-unreach", runner)
	runner.reply = func(string) ([]byte, error) { return nil, errors.New("ssh: connection lost") }

	err := sess.Close()

	require.ErrorIs(t, err, ErrRemoteUnreachable, "an unreachable host must not look like a closed session")
	assert.False(t, runner.ran("kill-session"))
}

func TestClose_should_BeNilAndKillNothing_When_RemoteSessionIsAbsent(t *testing.T) {
	t.Parallel()
	runner := &scriptedRemoteRunner{}
	sess := newRemoteSession(t, "rl-close-absent", runner)
	runner.reply = func(cmd string) ([]byte, error) {
		if strings.Contains(cmd, "list-sessions") {
			return []byte("other\n"), nil
		}
		return nil, exitStatusError{1}
	}

	require.NoError(t, sess.Close())
	assert.False(t, runner.ran("kill-session"))
}
