package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const userSecret = `{"env":{"TOKEN":"s3cret"}}`

// removedWorktreeWithSettings pauses a real worktree: ignored user settings, commit, remove.
func removedWorktreeWithSettings(t *testing.T) (string, *GitWorktree) {
	t.Helper()
	repoDir := globallyIgnoringRepo(t, "**/"+injectedSettings)
	path := filepath.Join(t.TempDir(), "wt")
	runGit(t, repoDir, "worktree", "add", "-b", "work", path)
	writeInjectedSettings(t, path, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]},"env":{"TOKEN":"s3cret"}}`)
	wt := NewGitWorktreeFromStorage(repoDir, path, "test-aside", "work", "")
	wt.settingsAsideRoot = filepath.Join(t.TempDir(), "aside")
	require.NoError(t, wt.CommitForRemoval("pause"))
	require.NoError(t, wt.Remove())
	require.NoFileExists(t, filepath.Join(path, injectedSettings))
	return path, wt
}

func TestSetup_should_RestoreSavedSettings_When_WorktreeIsRecreated(t *testing.T) {
	t.Parallel()
	path, wt := removedWorktreeWithSettings(t)

	require.NoError(t, wt.Setup())

	restored, err := os.ReadFile(filepath.Join(path, injectedSettings))
	require.NoError(t, err)
	assert.JSONEq(t, userSecret, string(restored), "hooks are injected afresh, so none are restored")

	// Restoring happens once: settings the user then deletes stay deleted.
	require.NoError(t, os.Remove(filepath.Join(path, injectedSettings)))
	require.NoError(t, wt.Setup())
	assert.NoFileExists(t, filepath.Join(path, injectedSettings))
	assert.Len(t, savedSettings(t, wt), 1, "the saved copy is kept")
}

func TestRestoreSettingsAside_should_LeaveTheCopyAside_When_ItMustNotBeWritten(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		prepare func(t *testing.T, path string)
		want    string // content of the settings file afterwards; empty for no file
	}{
		"a file already exists": {
			prepare: func(t *testing.T, path string) { writeInjectedSettings(t, path, `{"env":{"TOKEN":"newer"}}`) },
			want:    `{"env":{"TOKEN":"newer"}}`,
		},
		"git would now commit it": {
			prepare: func(t *testing.T, path string) { ignoreNothing(t, path) },
		},
		"the directory leads outside the worktree": {
			prepare: func(t *testing.T, path string) {
				require.NoError(t, os.Symlink(t.TempDir(), filepath.Join(path, ".claude")))
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path, wt := removedWorktreeWithSettings(t)
			runGit(t, wt.repoPath, "worktree", "prune")
			runGit(t, wt.repoPath, "worktree", "add", path, "work")
			tc.prepare(t, path)

			wt.restoreSettingsAside()

			got, err := os.ReadFile(filepath.Join(path, injectedSettings))
			if tc.want == "" {
				assert.ErrorIs(t, err, os.ErrNotExist)
			} else {
				assert.Equal(t, tc.want, string(got))
			}
			assert.Len(t, savedSettings(t, wt), 1)
		})
	}
}
