package git

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUniqueWorktreeSuffix_should_Differ_When_TheClockRepeats(t *testing.T) {
	t.Parallel()
	now := time.Now()

	assert.NotEqual(t, uniqueWorktreeSuffix(now), uniqueWorktreeSuffix(now))
}

// TestPreviewWorktreePath_ReturnsPrefixWithoutRandomSuffix verifies the preview matches
// the deterministic prefix NewGitWorktreeWithBranchAndExecutor computes, without the
// non-deterministic "_<random-suffix>" it appends at actual creation time.
func TestPreviewWorktreePath_ReturnsPrefixWithoutRandomSuffix(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	path, err := PreviewWorktreePath(repoDir, "My Feature Branch")
	require.NoError(t, err)

	worktreeDir, err := getWorktreeDirectory()
	require.NoError(t, err)

	expectedPrefix := filepath.Join(worktreeDir, sanitizeBranchName("My Feature Branch"))
	assert.Equal(t, expectedPrefix, path)
}

// TestPreviewWorktreePath_ErrorsOnNonGitRepo verifies preview fails fast (no filesystem
// mutation, no git subprocess calls) when repoPath isn't inside a git repository.
func TestPreviewWorktreePath_ErrorsOnNonGitRepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	_, err := PreviewWorktreePath(dir, "some-session")
	assert.Error(t, err)

	entries, readErr := os.ReadDir(dir)
	require.NoError(t, readErr)
	assert.Empty(t, entries, "PreviewWorktreePath must not create a directory or .git when repoPath is not a git repo")
}

// TestPreviewWorktreePath_DoesNotCreateRepoWhenPathIsMissing guards against a preview
// (called on every Omnibar keystroke) silently materializing a real git repository on
// disk — the mutating fallback findGitRepoRoot uses for the actual creation path must
// never be reachable from PreviewWorktreePath.
func TestPreviewWorktreePath_DoesNotCreateRepoWhenPathIsMissing(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	missingPath := filepath.Join(parent, "does-not-exist-yet")

	_, err := PreviewWorktreePath(missingPath, "some-session")
	assert.Error(t, err)

	_, statErr := os.Stat(missingPath)
	assert.True(t, os.IsNotExist(statErr), "PreviewWorktreePath must not create %s", missingPath)
}

// TestNewGitWorktreeWithBranch_ErrorsWhenRepoPathIsMissing guards against
// findGitRepoRoot's removed create-if-missing fallback: a repoPath that doesn't exist
// (e.g. transiently deleted mid-repair while backlog automation retries worktree
// creation) must produce an error, never a silently fabricated disconnected repo with
// a fake placeholder commit.
func TestNewGitWorktreeWithBranch_ErrorsWhenRepoPathIsMissing(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	missingPath := filepath.Join(parent, "does-not-exist-yet")

	_, _, err := NewGitWorktreeWithBranch(missingPath, "some-session", "")
	assert.Error(t, err)

	_, statErr := os.Stat(missingPath)
	assert.True(t, os.IsNotExist(statErr), "NewGitWorktreeWithBranch must not create %s", missingPath)
}

// TestNewGitWorktreeFromCommitSHA_ErrorsWhenRepoPathIsMissing is the
// NewGitWorktreeFromCommitSHA counterpart to
// TestNewGitWorktreeWithBranch_ErrorsWhenRepoPathIsMissing — both constructors call
// findGitRepoRoot internally and must reject a missing repoPath rather than fabricate one.
func TestNewGitWorktreeFromCommitSHA_ErrorsWhenRepoPathIsMissing(t *testing.T) {
	t.Parallel()
	parent := t.TempDir()
	missingPath := filepath.Join(parent, "does-not-exist-yet")

	_, _, err := NewGitWorktreeFromCommitSHA(missingPath, "some-session", "main", "deadbeef")
	assert.Error(t, err)

	_, statErr := os.Stat(missingPath)
	assert.True(t, os.IsNotExist(statErr), "NewGitWorktreeFromCommitSHA must not create %s", missingPath)
}

// TestPreviewWorktreePath_SanitizesSessionNameConsistently verifies the preview applies
// the same sanitization NewGitWorktreeWithBranchAndExecutor uses, so the prefix shown to
// the user matches what actual creation would produce.
func TestPreviewWorktreePath_SanitizesSessionNameConsistently(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	path, err := PreviewWorktreePath(repoDir, "Weird!!! Name///Here")
	require.NoError(t, err)

	worktreeDir, err := getWorktreeDirectory()
	require.NoError(t, err)

	expectedPrefix := filepath.Join(worktreeDir, sanitizeBranchName("Weird!!! Name///Here"))
	assert.Equal(t, expectedPrefix, path)
}
