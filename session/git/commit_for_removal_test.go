package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Whatever makes a commit silently record nothing, the caller is about to delete the
// directory, so content left behind must surface as an error.
func TestCommitForRemoval_should_Fail_When_CommitLeftContentBehind(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "work.txt"), []byte("work"), 0o600))
	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-removal", "main", "")
	wt.dirtyChecker = func(string) (bool, error) { return false, nil } // the commit is skipped

	require.ErrorIs(t, wt.CommitForRemoval("save"), ErrUncommittedAfterCommit)
}

// These still look dirty to the stat-based check after a commit and must not block removal.
func TestCommitForRemoval_should_Succeed_When_OnlyExpendableDifferencesRemain(t *testing.T) {
	t.Parallel()
	for name, dirty := range map[string]func(t *testing.T, dir string){
		"touched file": func(t *testing.T, dir string) {
			later := time.Now().Add(time.Hour)
			require.NoError(t, os.Chtimes(filepath.Join(dir, "README.md"), later, later))
		},
		"unignored scaffolding": func(t *testing.T, dir string) {
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".backlog-context.md"), []byte("ctx"), 0o600))
		},
		"injected hooks in an untracked file": func(t *testing.T, dir string) {
			writeInjectedSettings(t, dir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir := setupTestRepo(t)
			dirty(t, repoDir)
			wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-removal", "main", "")

			assert.NoError(t, wt.CommitForRemoval("save"))
		})
	}
}

// After `git checkout --orphan` HEAD is unborn while the index still holds the work.
func TestCommitForRemoval_should_CommitTheWork_When_HeadIsUnborn(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{"index only": "", "with an edit": "edited"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repoDir := setupTestRepo(t)
			runGit(t, repoDir, "checkout", "--orphan", "fresh")
			if change != "" {
				require.NoError(t, os.WriteFile(filepath.Join(repoDir, "README.md"), []byte(change), 0o600))
			}
			wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-removal", "main", "")

			dirty, err := wt.IsDirtyUncached()
			require.NoError(t, err)
			require.True(t, dirty)
			require.NoError(t, wt.CommitForRemoval("save"))

			assert.Equal(t, "README.md", strings.TrimSpace(runGit(t, repoDir, "ls-tree", "--name-only", "fresh")))
			if change != "" {
				assert.Equal(t, change, runGit(t, repoDir, "show", "fresh:README.md"))
			}
		})
	}
}
