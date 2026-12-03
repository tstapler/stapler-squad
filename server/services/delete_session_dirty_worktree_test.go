package services

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	connect "connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/sessioncreate"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/shells"
)

// attachDirtyWorktree gives inst a real worktree holding an untracked file and returns that
// file's path.
func attachDirtyWorktree(t *testing.T, inst *instance.Instance, name string) string {
	t.Helper()
	wt, _, err := git.NewGitWorktree(svctest.NewDraftPRTestRepo(t), name)
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	inst.SetGitWorktree(wt)

	precious := filepath.Join(wt.GetWorktreePath(), "precious.txt")
	require.NoError(t, os.WriteFile(precious, []byte("uncommitted work"), 0o644))
	return precious
}

// Destroy() is skipped for an unstarted session, but a shell can already exist; deleting it must stop it.
func TestCleanupPartialCreation_should_StopShells_When_SessionNeverStarted(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "cleanup-shells"})
	inst.Shells().AddShellInMemory(&shells.Shell{ID: "a", Status: shells.ShellStatusRunning})

	require.NoError(t, sessioncreate.CleanupPartialCreation(inst, false))

	got := inst.Shells().ListShellsInMemory()
	require.Len(t, got, 1)
	assert.Equal(t, shells.ShellStatusStopped, got[0].Status)
}

func TestCleanupPartialCreation_should_KeepDirtyWorktree_When_NotForced(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "cleanup-dirty-keep"})
	precious := attachDirtyWorktree(t, inst, "cleanup-dirty-keep")

	err := sessioncreate.CleanupPartialCreation(inst, false)

	require.ErrorIs(t, err, instance.ErrWorktreeDirty)
	assert.FileExists(t, precious)
}

func TestCleanupPartialCreation_should_RemoveDirtyWorktree_When_Forced(t *testing.T) {
	t.Parallel()
	inst := instance.NewWithData(fields.Data{Title: "cleanup-dirty-force"})
	precious := attachDirtyWorktree(t, inst, "cleanup-dirty-force")

	require.NoError(t, sessioncreate.CleanupPartialCreation(inst, true))

	assert.NoFileExists(t, precious)
}

func TestDeleteSession_should_RefuseDirtyWorktree_When_NotForced(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := newCreateTestService(t, storage)
	t.Cleanup(func() { svc.Shutdown() })
	inst := newCancelTestInstance(t, svc, storage, "delete-dirty-refused", false)
	precious := attachDirtyWorktree(t, inst, "delete-dirty-refused")

	_, err := svc.DeleteSession(context.Background(), connect.NewRequest(&sessionv1.DeleteSessionRequest{
		Id: "delete-dirty-refused",
	}))

	require.Error(t, err)
	assert.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
	assert.NotNil(t, svc.ReviewQueuePoller.FindInstance("delete-dirty-refused"), "a refused delete must leave the session registered")
	assert.FileExists(t, precious)
}

func TestDeleteSession_should_DiscardDirtyWorktree_When_Forced(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := newCreateTestService(t, storage)
	t.Cleanup(func() { svc.Shutdown() })
	inst := newCancelTestInstance(t, svc, storage, "delete-dirty-forced", false)
	precious := attachDirtyWorktree(t, inst, "delete-dirty-forced")

	resp, err := svc.DeleteSession(context.Background(), connect.NewRequest(&sessionv1.DeleteSessionRequest{
		Id:    "delete-dirty-forced",
		Force: true,
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.Success)

	svc.deleteCleanupWG.Wait() // cleanup runs in the background after the RPC returns
	assert.NoFileExists(t, precious)
}
