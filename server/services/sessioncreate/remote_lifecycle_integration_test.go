package sessioncreate

// Story: a remote session must survive a restart and then close cleanly. The session is created on
// an in-process sshd that runs real commands, saved as a storage record, reloaded the way
// LoadInstances does (the transport is looked up by name, so nothing from creation is carried
// over), then destroyed. The reloaded instance used to come back as a local session, so close
// left the remote worktree, branch and tmux session behind.
//
// Not parallel: it installs the process-wide remote transport resolver, and the shared fixtures
// swap the process-global keyring backend.

import (
	"context"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/importer"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/tmux"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// spyTransport records every command that goes through the remote runner.
type spyTransport struct {
	proccontract.RemoteTransport
	mu   sync.Mutex
	cmds []string
}

type spyingRunner struct {
	tmux.CommandRunner
	t *spyTransport
}

func (s *spyingRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	s.t.mu.Lock()
	s.t.cmds = append(s.t.cmds, name+" "+strings.Join(args, " "))
	s.t.mu.Unlock()
	return s.CommandRunner.Run(ctx, dir, name, args...)
}

func (s *spyingRunner) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return s.CommandRunner.Start(ctx, dir, name, args...)
}

func (s *spyTransport) Runner() tmux.CommandRunner {
	return &spyingRunner{CommandRunner: s.RemoteTransport.Runner(), t: s}
}

func (s *spyTransport) ran(sub string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.cmds {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

func TestRemoteSession_should_StayRemoteAndCloseCleanly_When_ReloadedFromStorage(t *testing.T) {
	requireTmux(t)
	env := newRemoteCreateEnv(t, startInProcessSSHD(t))
	const title = "reload-close"
	created := env.create(t, title)
	env.requireWorktreeAndTmux(t, created, title)

	spy := &spyTransport{}
	reg := env.f.deps.Remotes()
	instance.SetRemoteTransportResolver(func(name string) (proccontract.RemoteTransport, error) {
		tr, err := reg.Transport(name)
		if err != nil {
			return nil, err
		}
		spy.RemoteTransport = tr
		return spy, nil
	})
	t.Cleanup(func() { instance.SetRemoteTransportResolver(nil) })

	sha, err := safeexec.CommandContext(context.Background(), "git", "-C", env.repoPath, "rev-parse", "HEAD").Output()
	require.NoError(t, err)
	record := domain.InstanceData{
		Title: title, Path: env.repoPath, Program: "sh", Status: domain.Active, SessionType: domain.SessionTypeExistingWorktree,
		Branch: created.branch, RemoteName: env.remote.Name, TmuxServerSocket: env.f.socket,
		Worktree: domain.GitWorktreeData{
			RepoPath: env.repoPath, WorktreePath: created.worktreePath, SessionName: title,
			BranchName: created.branch, BaseCommitSHA: strings.TrimSpace(string(sha)),
		},
	}

	inst, err := instance.FromInstanceData(record)
	require.NoError(t, err)
	t.Cleanup(func() { inst.Driver().Stop(); inst.Driver().Join() })

	require.True(t, inst.IsRemote(), "a reloaded remote record must keep its remote target")
	require.Equal(t, env.remote.Name, inst.ToInstanceData().RemoteName)
	require.True(t, inst.Terminal().IsBackendProcessAlive(), "liveness must ask the remote tmux")
	require.NotEqual(t, domain.Paused, inst.GetLifecycleStatus(), "the remote worktree must not read as missing")

	require.NoError(t, inst.Destroy())

	_, statErr := os.Stat(created.worktreePath)
	assert.True(t, os.IsNotExist(statErr), "remote worktree must be removed")
	has := func() bool {
		cmd := safeexec.CommandContext(context.Background(), tmux.Binary(), tmux.ResolveSocket(env.f.socket).Args("has-session", "-t", "staplersquad_"+title)...)
		return cmd.Run() != nil
	}
	wait.RequireEventually(t, has, 10*time.Second, 50*time.Millisecond, "remote tmux session must be killed")
	branches, err := safeexec.CommandContext(context.Background(), "git", "-C", env.repoPath, "branch", "--list", created.branch).Output()
	require.NoError(t, err)
	assert.Empty(t, strings.TrimSpace(string(branches)), "the merged session branch must be deleted")
	assert.True(t, spy.ran("kill-session"), "the tmux kill must go through the remote runner")
	assert.True(t, spy.ran("worktree remove"), "the worktree removal must go through the remote runner")
}

// A remote Directory session has no branch and no worktree. CreateManagedInstance used to stat its
// path on the local disk and fail not_found after the remote tmux session already existed.
func TestRemoteDirectorySession_should_EndActiveAndKillTmuxOnClose_When_CreatedWithoutABranch(t *testing.T) {
	requireTmux(t)
	env := newRemoteCreateEnv(t, startInProcessSSHD(t))
	const title = "remote-directory"
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	remoteDir := t.TempDir()

	target, _, _, sessionType, branch, _, err := env.f.handler().setupRemoteSessionTarget(ctx,
		&sessionv1.CreateSessionRequest{Title: title}, &config.Config{BranchPrefix: "session/"},
		env.remote, true, domain.SessionTypeDirectory, remoteDir, "", "sh")
	require.NoError(t, err)
	require.Empty(t, branch)
	require.Equal(t, domain.SessionTypeDirectory, sessionType, "a directory session is not remapped to a worktree attach")
	tmuxAlive := func() bool {
		cmd := safeexec.CommandContext(context.Background(), tmux.Binary(), tmux.ResolveSocket(env.f.socket).Args("has-session", "-t", "staplersquad_"+title)...)
		return cmd.Run() == nil
	}
	wait.RequireEventually(t, tmuxAlive, 10*time.Second, 50*time.Millisecond, "remote tmux session must exist")

	// The in-process sshd shares this machine's disk, so remove the directory to stand in for a path
	// that exists only on the remote host: the local stat in CreateManagedInstance must not run.
	require.NoError(t, os.RemoveAll(remoteDir))

	inst, err := importer.CreateManagedInstance(ctx, importer.CreateManagedInstanceParams{
		Options: instance.InstanceOptions{
			Title: title, Path: remoteDir, Program: "sh", SessionType: sessionType,
			ExecutionTarget: target, TmuxServerSocket: env.f.socket,
		},
		Storage: env.f.storage,
	})
	require.NoError(t, err, "creating a remote directory session must not check the local disk")
	t.Cleanup(func() { inst.Driver().Stop(); inst.Driver().Join(); _ = inst.Destroy() })

	env.f.handler().RunResolutionPipeline(ctx, PipelineParams{
		Instance: inst, Epoch: inst.CreationEpoch(), Title: title, RootDir: inst.GetEffectiveRootDir(),
	})

	status, reason := inst.StatusAndFailureReason()
	require.Equal(t, domain.Active, status, "failure reason: %q", reason)
	require.True(t, inst.IsRemote())

	require.NoError(t, inst.Destroy())
	wait.RequireEventually(t, func() bool { return !tmuxAlive() }, 10*time.Second, 50*time.Millisecond, "remote tmux session must be killed on close")
}
