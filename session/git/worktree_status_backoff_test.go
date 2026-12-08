package git

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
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
	_, failure := g.IsDirty()
	require.Error(t, failure)

	assert.True(t, g.ShouldLogStatusError(failure))
	for i := 0; i < 5; i++ {
		assert.False(t, g.ShouldLogStatusError(failure))
	}
	// Recovery clears the memory so a later failure logs again.
	g.dirtyChecker = func(string) (bool, error) { return false, nil }
	g.InvalidateDirtyCache()
	_, err := g.IsDirty()
	require.NoError(t, err)
	assert.False(t, g.GitStatusUnavailable())
	assert.True(t, g.ShouldLogStatusError(failure), "same failure after recovery must log again")
}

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

func TestCommitPath_should_RetryImmediately_When_ErrorIsCached(t *testing.T) {
	t.Parallel()
	g := newBrokenWorktree(t)
	_, err := g.IsDirty()
	require.Error(t, err)
	g.dirtyChecker = func(string) (bool, error) { return true, nil } // worktree repaired
	dirty, err := g.isDirtyForUserAction()
	require.NoError(t, err)
	assert.True(t, dirty)
	assert.False(t, g.GitStatusUnavailable())
}

func TestIsDirty_should_CacheSecondFailureForTwoMinutes(t *testing.T) {
	t.Parallel()
	g := newBrokenWorktree(t)
	_, _ = g.IsDirty()
	st := g.isDirtyCache.Load().(dirtyCacheState)
	st.time = time.Now().Add(-IsDirtyErrorCacheTTL - time.Second)
	g.isDirtyCache.Store(st)
	calls := 0
	g.dirtyChecker = func(string) (bool, error) { calls++; return false, errors.New("boom") }
	_, _ = g.IsDirty() // 2nd failure
	st = g.isDirtyCache.Load().(dirtyCacheState)
	st.time = time.Now().Add(-IsDirtyErrorCacheTTL - time.Second) // past 60s, inside 2m
	g.isDirtyCache.Store(st)
	_, _ = g.IsDirty()
	assert.Equal(t, 1, calls, "second failure must be cached beyond 60s")
}

func TestIsDirty_should_CountOneFailure_When_ConcurrentCallersShareResult(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g := newBrokenWorktree(t)
		release := make(chan struct{})
		g.dirtyChecker = func(string) (bool, error) { <-release; return false, errors.New("boom") }
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); _, _ = g.IsDirty() }()
		}
		synctest.Wait() // every caller is now blocked in, or on, the one flight
		close(release)
		wg.Wait()
		assert.Equal(t, 1, g.isDirtyCache.Load().(dirtyCacheState).failures)
	})
}
