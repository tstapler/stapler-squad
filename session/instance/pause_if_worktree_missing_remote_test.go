package instance

import (
	"context"
	"errors"
	"io"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance/fields"
)

type countingRemoteRunner struct{ calls atomic.Int32 }

func (r *countingRemoteRunner) Run(context.Context, string, string, ...string) ([]byte, error) {
	r.calls.Add(1)
	return nil, errors.New("connection reset")
}

func (r *countingRemoteRunner) Start(context.Context, string, string, ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return nil, nil, nil, errors.New("not used")
}

func (r *countingRemoteRunner) IsRemote() bool { return true }

// Load must not wait on a remote host (up to 30s per session): the health check asks later.
func TestPauseIfWorktreeMissing_should_NotAskRemoteHost_When_WorktreeIsRemote(t *testing.T) {
	t.Parallel()
	runner := &countingRemoteRunner{}
	inst := NewWithData(fields.Data{Title: "remote-load", Status: domain.Active, IsManaged: true})
	inst.GitManager().SetWorktree(git.NewGitWorktreeFromStorage("/remote/repo", "/remote/only/worktree", "remote-load", "b", "sha", git.WithCommandRunner(runner)))

	pauseIfWorktreeMissing(inst)

	assert.Zero(t, runner.calls.Load(), "no remote round trip while loading instances")
	assert.False(t, inst.Paused())
}
