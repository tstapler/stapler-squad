package git

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A worktree whose .git file points at a vanished gitdir (the /tmp-main-repo case).
func newBrokenWorktree(t *testing.T) *GitWorktree {
	t.Helper()
	dir := t.TempDir()
	gitFile := "gitdir: " + filepath.Join(dir, "gone", ".git", "worktrees", "x") + "\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git"), []byte(gitFile), 0o600))
	return NewGitWorktreeFromStorageWithExecutor(dir, dir, "broken", "b", "")
}

func TestIsDirty_should_ReportUnavailableAndCacheError_When_WorktreeIsNotAGitRepo(t *testing.T) {
	t.Parallel()
	g := newBrokenWorktree(t)
	calls := 0
	real := worktreeIsDirty
	g.dirtyChecker = func(p string) (bool, error) { calls++; return real(p) }

	assert.False(t, g.GitStatusUnavailable())
	for i := 0; i < 20; i++ {
		_, err := g.IsDirty()
		require.Error(t, err)
	}
	assert.Equal(t, 1, calls, "cached error must not re-run the check every poll")
	assert.True(t, g.GitStatusUnavailable())
}

func TestShouldLogStatusError_should_LogOncePerStateChange(t *testing.T) {
	t.Parallel()
	g := newBrokenWorktree(t)
	_, err := g.IsDirty()
	require.Error(t, err)

	assert.True(t, g.ShouldLogStatusError(err))
	for i := 0; i < 5; i++ {
		assert.False(t, g.ShouldLogStatusError(err))
	}
	// Recovery clears the memory so a later failure logs again.
	g.dirtyChecker = func(string) (bool, error) { return false, nil }
	g.InvalidateDirtyCache()
	_, err = g.IsDirty()
	require.NoError(t, err)
	assert.False(t, g.GitStatusUnavailable())
	assert.True(t, g.ShouldLogStatusError(errors.New(err2)))
}

const err2 = "failed to check worktree status: again"

func TestDirtyErrorBackoff_should_DoubleAndCap(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 60*time.Second, dirtyErrorBackoff(1))
	assert.Equal(t, 2*time.Minute, dirtyErrorBackoff(2))
	assert.Equal(t, 4*time.Minute, dirtyErrorBackoff(3))
	assert.Equal(t, IsDirtyErrorCacheMaxTTL, dirtyErrorBackoff(50))
}

func TestIsDirty_should_GrowFailureCount_When_ErrorTTLExpires(t *testing.T) {
	t.Parallel()
	g := newBrokenWorktree(t)
	_, _ = g.IsDirty()
	st := g.isDirtyCache.Load().(dirtyCacheState)
	st.time = time.Now().Add(-2 * IsDirtyErrorCacheTTL) // expire
	g.isDirtyCache.Store(st)
	_, _ = g.IsDirty()
	assert.Equal(t, 2, g.isDirtyCache.Load().(dirtyCacheState).failures)
}
