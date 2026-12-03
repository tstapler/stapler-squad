package git

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const injectedSettings = ".claude/settings.local.json"

func writeInjectedSettings(t *testing.T, repoDir, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(repoDir, ".claude"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, injectedSettings), []byte(content), 0o600))
}

// The hook config stapler-squad writes into a worktree must not reach the base branch via a
// commit it makes itself, even when the repo does not ignore the file.
func TestCommitChanges_should_LeaveInjectedHookSettingsOut_When_RepoDoesNotIgnoreThem(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	writeInjectedSettings(t, repoDir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))

	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-injected", "main", "")
	require.NoError(t, wt.CommitChanges("variant work"))

	tracked := runGit(t, repoDir, "ls-files")
	assert.Contains(t, tracked, "feature.txt")
	assert.NotContains(t, tracked, injectedSettings)
	assert.FileExists(t, filepath.Join(repoDir, injectedSettings))
}

// A repo that tracks the file keeps its committed version: hooks merged into it stay local,
// and it is not recorded as deleted.
func TestCommitChanges_should_KeepCommittedSettings_When_HooksWereInjectedIntoATrackedFile(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	writeInjectedSettings(t, repoDir, `{"permissions":{}}`)
	runGit(t, repoDir, "add", "-f", injectedSettings)
	runGit(t, repoDir, "commit", "-m", "track settings")
	writeInjectedSettings(t, repoDir, `{"permissions":{},"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)
	require.NoError(t, os.WriteFile(filepath.Join(repoDir, "feature.txt"), []byte("work"), 0o600))

	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-injected", "main", "")
	require.NoError(t, wt.CommitChanges("variant work"))

	assert.Equal(t, `{"permissions":{}}`, runGit(t, repoDir, "show", "HEAD:"+injectedSettings))
	assert.NotContains(t, runGit(t, repoDir, "show", "--stat", "HEAD"), "settings.local.json")
}

func TestCommitChanges_should_NotCommit_When_InjectedSettingsAreTheOnlyChange(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	head := runGit(t, repoDir, "rev-parse", "HEAD")
	writeInjectedSettings(t, repoDir, `{"hooks":{"PermissionRequest":[`+injectedHookGroup+`]}}`)

	wt := NewGitWorktreeFromStorage(repoDir, repoDir, "test-injected", "main", "")
	require.NoError(t, wt.CommitChanges("noop"))

	assert.Equal(t, head, runGit(t, repoDir, "rev-parse", "HEAD"))
}
