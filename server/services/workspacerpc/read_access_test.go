package workspacerpc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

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

// Reads fall back to the main checkout once a worktree is gone; a finished
// (archived or hidden) session must not be answered from there.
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
