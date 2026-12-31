package backlogsvc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/headless"
	"github.com/tstapler/stapler-squad/session/instance"
)

// Runs two items' re-reviews through a real Pool into a fake claude script. Covers per-key
// session reuse (which would join their conversations) and tool access: the diff is
// untrusted input, so each call must disable tools and run in an empty, disposable directory.
func TestTriggerReReview_should_NotShareAConversationOrGrantTools_When_ReviewingADiff(t *testing.T) {
	t.Parallel()
	storage, repo := createTestStorageWithRepo(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)

	out := t.TempDir()
	script := filepath.Join(t.TempDir(), "claude.sh")
	require.NoError(t, os.WriteFile(script, []byte(`n=1; while [ -e "`+out+`/argv.$n" ]; do n=$((n+1)); done
printf '%s\n' "$@" > "`+out+`/argv.$n"
pwd > "`+out+`/cwd.$n"
ls -A > "`+out+`/ls.$n"
echo '{"type":"result","session_id":"conv-'$n'","result":"{}"}'
`), 0o600))
	svc.SetHeadlessPool(headless.NewPoolWithRunner(headless.PoolConfig{}, headless.NewShellWrappedProcessRunnerForTesting(script)))
	svc.SetCapabilityCheck(headless.NewPassedCapabilitySelfCheckForTesting())

	for range 2 {
		itemID := setupItemWithWorkDiff(t, storage, repo)
		_, err := svc.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: itemID}))
		require.NoError(t, err)
	}

	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(out, name))
		require.NoError(t, err)
		return string(b)
	}
	assert.NotContains(t, read("argv.2"), "\n--resume\n", "second item resumed the first item's conversation")
	for _, n := range []string{"1", "2"} {
		argv := read("argv." + n)
		assert.Contains(t, argv, "\n--tools\n\n--strict-mcp-config\n--disable-slash-commands\n--restricted\n")
		assert.NotContains(t, argv, "--allowedTools")
		assert.NotContains(t, argv, "--permission-mode")
		assert.Empty(t, read("ls."+n), "work dir must be empty")
		assert.NoDirExists(t, strings.TrimSpace(read("cwd."+n)), "work dir must be removed after the call")
	}
}

// setupItemWithWorkDiff returns an item in review whose work session has a
// committed diff, which is what routes a re-review down the diff path.
func setupItemWithWorkDiff(t *testing.T, storage *session.Storage, repo *session.EntRepository) string {
	t.Helper()
	repoDir := t.TempDir()
	svctest.InitGitRepoWithCommit(t, repoDir)
	svctest.RunGitTestCmd(t, repoDir, "branch", "-M", "main")
	base := strings.TrimSpace(svctest.RunGitTestCmd(t, repoDir, "rev-parse", "HEAD"))

	branch := "backlog/isolation"
	worktreeDir := t.TempDir()
	svctest.RunGitTestCmd(t, repoDir, "worktree", "add", "-b", branch, worktreeDir, "main")
	require.NoError(t, os.WriteFile(filepath.Join(worktreeDir, "feature.txt"), []byte("work\n"), 0o644))
	svctest.RunGitTestCmd(t, worktreeDir, "add", "feature.txt")
	svctest.RunGitTestCmd(t, worktreeDir, "commit", "-m", "feature")

	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "isolation item", RepoPath: repoDir, Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)
	itemID := item.ID
	uuid := "work-" + itemID
	_, err = storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: itemID, SessionUUID: uuid, SessionRole: instance.SessionRoleWork,
	})
	require.NoError(t, err)
	now := time.Now()
	require.NoError(t, repo.Create(t.Context(), domain.InstanceData{
		Title: uuid, UUID: uuid, Path: worktreeDir, WorkingDir: worktreeDir, Branch: branch,
		Status: domain.Paused, Program: "claude", CreatedAt: now, UpdatedAt: now,
		Worktree: domain.GitWorktreeData{
			RepoPath: repoDir, WorktreePath: worktreeDir, SessionName: uuid,
			BranchName: branch, BaseCommitSHA: base,
		},
	}))
	return itemID
}
