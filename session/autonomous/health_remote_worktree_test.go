package autonomous

import (
	"context"
	"errors"
	"io"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

// testDirRunner answers `test -d` on the "remote host" and counts the calls.
type testDirRunner struct {
	err   error
	calls atomic.Int32
}

func (r *testDirRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	if name == "test" && len(args) > 0 && strings.HasPrefix(strings.Join(args, " "), "-d ") {
		r.calls.Add(1)
	}
	return nil, r.err
}

func (r *testDirRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}

func (r *testDirRunner) IsRemote() bool { return true }

func remoteWorktreeInstance(t *testing.T, runner *testDirRunner) *instance.Instance {
	t.Helper()
	inst := instance.NewWithData(fields.Data{Title: "remote", Status: domain.Active, IsManaged: true})
	// A worktree path that exists only on the remote host.
	gw := git.NewGitWorktreeFromStorage("/remote/repo", "/remote/only/worktree", "remote", "b", "sha", git.WithCommandRunner(runner))
	inst.GitManager().SetWorktree(gw)
	return inst
}

// A remote worktree is never on this machine's disk, so a local stat flagged every healthy remote
// session as having a missing worktree.
func TestCheckWorktreeHealth_should_AskTheRemoteHost_When_WorktreeIsRemote(t *testing.T) {
	t.Parallel()
	runner := &testDirRunner{}
	result := HealthCheckResult{IsHealthy: true}

	checkWorktreeHealth(remoteWorktreeInstance(t, runner), &result)

	assert.True(t, result.IsHealthy, "issues: %v", result.Issues)
	assert.EqualValues(t, 1, runner.calls.Load(), "existence must be checked on the remote host")
}

func TestCheckWorktreeHealth_should_FlagMissing_When_RemoteHostSaysNoSuchDirectory(t *testing.T) {
	t.Parallel()
	runner := &testDirRunner{err: &exec.ExitError{}}
	result := HealthCheckResult{IsHealthy: true}

	checkWorktreeHealth(remoteWorktreeInstance(t, runner), &result)

	require.False(t, result.IsHealthy)
	assert.Contains(t, result.Issues[0], "Worktree path doesn't exist")
}

func TestCheckWorktreeHealth_should_StayHealthy_When_RemoteHostIsUnreachable(t *testing.T) {
	t.Parallel()
	runner := &testDirRunner{err: errors.New("connection reset")}
	result := HealthCheckResult{IsHealthy: true}

	checkWorktreeHealth(remoteWorktreeInstance(t, runner), &result)

	assert.True(t, result.IsHealthy, "an unreachable host must not read as a deleted worktree")
	assert.Empty(t, result.Issues)
}
