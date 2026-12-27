package workspacerpc

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
	instancepkg "github.com/tstapler/stapler-squad/session/instance"
)

type oneInstance struct{ inst *instancepkg.Instance }

func (f oneInstance) FindLiveInstance(string) *instancepkg.Instance { return f.inst }

func worktreeSession(t *testing.T, archived, hidden, worktreeOnDisk bool) *WorkspaceService {
	t.Helper()
	repo, worktree := t.TempDir(), filepath.Join(t.TempDir(), "wt")
	if worktreeOnDisk {
		require.NoError(t, os.Mkdir(worktree, 0o750))
	}
	data := domain.InstanceData{
		Title: "read-" + t.Name(), Path: repo, Program: "claude", Status: domain.Paused, Hidden: hidden,
		Worktree: domain.GitWorktreeData{RepoPath: repo, WorktreePath: worktree, BranchName: "b"},
	}
	if archived {
		now := time.Now()
		data.ArchivedAt = &now
	}
	inst, err := instancepkg.FromInstanceData(data)
	require.NoError(t, err)
	ws := NewWorkspaceService(nil, nil)
	ws.SetLiveFinder(oneInstance{inst})
	return ws
}

func TestGetVCSStatus_ShouldReportAnUnavailableWorktree_When_SessionIsArchivedOrHidden(t *testing.T) {
	for name, c := range map[string]struct{ archived, hidden bool }{
		"archived": {archived: true}, "hidden": {hidden: true},
	} {
		t.Run(name, func(t *testing.T) {
			ws := worktreeSession(t, c.archived, c.hidden, false)

			resp, err := ws.GetVCSStatus(context.Background(), connect.NewRequest(&sessionv1.GetVCSStatusRequest{Id: "id"}))

			require.NoError(t, err)
			assert.Equal(t, "session worktree is not available", resp.Msg.Error)
		})
	}
}

// A finished (archived or hidden) session without its worktree reports it unavailable.
func TestGetWorkspace_ShouldRefuseTheFallbackCheckout_When_SessionIsArchivedOrHidden(t *testing.T) {
	for name, c := range map[string]struct {
		archived, hidden, onDisk bool
		refusal                  connect.Code // 0: readable
	}{
		"archived, worktree gone":    {archived: true, refusal: connect.CodeFailedPrecondition},
		"hidden, worktree gone":      {hidden: true, refusal: connect.CodePermissionDenied},
		"archived, worktree on disk": {archived: true, onDisk: true},
		"hidden, worktree on disk":   {hidden: true, onDisk: true},
		"paused, worktree gone":      {},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := worktreeSession(t, c.archived, c.hidden, c.onDisk).GetWorkspace("id")
			if c.refusal != 0 {
				assert.Equal(t, c.refusal, connect.CodeOf(err))
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
