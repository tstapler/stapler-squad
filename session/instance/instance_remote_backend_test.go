package instance

import (
	"context"
	"testing"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/proccontract"
	"github.com/tstapler/stapler-squad/session/sshtransport"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"

	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/statusmgr"
)

type attachRecorder struct {
	backend.Backend
	locs      []backend.RepoLocation
	branchErr error
}

func (r *attachRecorder) ResolveRef(_ context.Context, loc backend.RepoLocation, _ backend.RefName) (backend.CommitSHA, error) {
	r.locs = append(r.locs, loc)
	return "0123456789abcdef0123456789abcdef01234567", nil
}

func (r *attachRecorder) CurrentBranch(_ context.Context, loc backend.RepoLocation) (backend.BranchName, error) {
	r.locs = append(r.locs, loc)
	if r.branchErr != nil {
		return "", r.branchErr
	}
	return "feature-x", nil
}

func attachRemoteWorktree(t *testing.T, rec *attachRecorder) (*Instance, proccontract.RemoteExecutionTarget) {
	t.Helper()
	runner := sshtransport.NewSSHRunner(sshtransport.SSHTarget{Name: "box", Addr: "127.0.0.1:1"}, ssh.ClientConfig{})
	target := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "box", Host: "127.0.0.1:1"}, runner, sshtransport.NewSSHPtyFactory(runner))
	inst := func() *Instance {
		built := NewWithData(fields.Data{
			Title:            "remote-attach",
			Path:             "/srv/repo",
			SessionType:      domain.SessionTypeExistingWorktree,
			ExistingWorktree: "/srv/wt",
		})
		built.ExecutionTarget = target
		built.GitBackend = rec
		return built
	}()
	require.NoError(t, inst.setupFirstTimeWorktree())
	return inst, target
}

// TestSetupFirstTimeWorktree_RemoteAttach_ResolvesViaBackendWithTargetRunner pins that the remote
// attach lookups run through the injected Backend on a Remote location carrying the execution
// target's own runner (the identical value), never a Local one.
func TestSetupFirstTimeWorktree_RemoteAttach_ResolvesViaBackendWithTargetRunner(t *testing.T) {
	t.Parallel()
	rec := &attachRecorder{}
	inst, target := attachRemoteWorktree(t, rec)

	require.Len(t, rec.locs, 2, "ResolveRef and CurrentBranch")
	for _, loc := range rec.locs {
		remote, ok := loc.(backend.Remote)
		require.True(t, ok, "remote attach must never be located locally, got %T", loc)
		assert.Equal(t, backend.RemoteHost("box"), remote.Host)
		assert.Equal(t, "/srv/wt", remote.Dir())
		assert.Same(t, target.Runner(), remote.Runner)
	}
	assert.Equal(t, "feature-x", inst.Branch)
}

func TestSetupFirstTimeWorktree_RemoteAttach_DetachedHeadKeepsUnknownBranch(t *testing.T) {
	t.Parallel()
	inst, _ := attachRemoteWorktree(t, &attachRecorder{branchErr: backend.ErrDetachedHead})
	assert.Equal(t, "unknown", inst.Branch)
}

// CreateSession records the remote new_worktree divergence warning on the instance before the async
// start attaches the worktree; the attach must not clear it.
func TestSetupFirstTimeWorktree_RemoteAttach_should_KeepTheWarningCreateSessionRecorded(t *testing.T) {
	t.Parallel()
	runner := sshtransport.NewSSHRunner(sshtransport.SSHTarget{Name: "box", Addr: "127.0.0.1:1"}, ssh.ClientConfig{})
	target := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "box", Host: "127.0.0.1:1"}, runner, sshtransport.NewSSHPtyFactory(runner))
	inst := NewWithData(fields.Data{
		Title:            "remote-warning",
		Path:             "/srv/repo",
		SessionType:      domain.SessionTypeExistingWorktree,
		ExistingWorktree: "/srv/wt",
		CreationWarning:  "branched from main, not the ambient branch",
	})
	inst.ExecutionTarget = target
	inst.GitBackend = &attachRecorder{}

	require.NoError(t, inst.setupFirstTimeWorktree())

	assert.Equal(t, "branched from main, not the ambient branch", inst.GetCreationWarning())
}

// A remote session has no local PTY (its terminal streams through the remote PTY factory), so the
// local-PTY controller cannot start and must not be attempted: it logged a WARN "failed to start
// controller ... PTY not initialized" on every fresh remote create.
func TestStartController_should_SkipWithoutError_When_TheTargetIsRemote(t *testing.T) {
	t.Parallel()
	runner := sshtransport.NewSSHRunner(sshtransport.SSHTarget{Name: "box", Addr: "127.0.0.1:1"}, ssh.ClientConfig{})
	target := proccontract.NewRemoteExecutionTarget(proccontract.RemoteTarget{Name: "box", Host: "127.0.0.1:1"}, runner, sshtransport.NewSSHPtyFactory(runner))
	inst := NewWithData(fields.Data{Title: "remote-no-controller"})
	inst.ExecutionTarget = target
	inst.SetStatusManager(statusmgr.NewInstanceStatusManager())
	inst.started().Store(true)

	require.NoError(t, inst.StartController())
	assert.False(t, inst.controllerManager.HasController())
}
