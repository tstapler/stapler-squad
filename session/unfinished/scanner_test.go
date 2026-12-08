package unfinished

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// ---- ParseAllWorktrees ---------------------------------------------------

func TestParseAllWorktrees_Normal(t *testing.T) {
	t.Parallel()
	input := `worktree /home/user/project
HEAD abc123
branch refs/heads/main

worktree /home/user/project-feature
HEAD def456
branch refs/heads/feature-auth

`
	results := ParseAllWorktrees(input)
	require.Len(t, results, 2)
	assert.Equal(t, "/home/user/project", results[0].Path)
	assert.Equal(t, "main", results[0].Branch)
	assert.Equal(t, "abc123", results[0].HEAD)
	assert.False(t, results[0].IsBare)
	assert.False(t, results[0].IsDetached)

	assert.Equal(t, "feature-auth", results[1].Branch)
}

func TestParseAllWorktrees_Bare(t *testing.T) {
	t.Parallel()
	input := `worktree /srv/repo.git
HEAD 0000000000000000000000000000000000000000
bare

`
	results := ParseAllWorktrees(input)
	require.Len(t, results, 1)
	assert.True(t, results[0].IsBare)
	assert.Equal(t, "", results[0].Branch)
}

func TestParseAllWorktrees_Detached(t *testing.T) {
	t.Parallel()
	input := `worktree /tmp/wt-detached
HEAD deadbeef
detached

`
	results := ParseAllWorktrees(input)
	require.Len(t, results, 1)
	assert.True(t, results[0].IsDetached)
	assert.Equal(t, "", results[0].Branch)
}

func TestParseAllWorktrees_Prunable(t *testing.T) {
	t.Parallel()
	input := `worktree /tmp/wt-prunable
HEAD cafebabe
branch refs/heads/old-branch
prunable gitdir file points to non-existent location

`
	results := ParseAllWorktrees(input)
	require.Len(t, results, 1)
	assert.True(t, results[0].IsPrunable)
	assert.Equal(t, "old-branch", results[0].Branch)
}

func TestParseAllWorktrees_Locked(t *testing.T) {
	t.Parallel()
	input := `worktree /tmp/wt-locked
HEAD 1234abcd
branch refs/heads/locked-branch
locked

`
	results := ParseAllWorktrees(input)
	require.Len(t, results, 1)
	assert.True(t, results[0].IsLocked)
}

func TestParseAllWorktrees_Empty(t *testing.T) {
	t.Parallel()
	results := ParseAllWorktrees("")
	assert.Empty(t, results)
}

// ---- ScanResult.IsUnfinished --------------------------------------------

func TestIsUnfinished_Uncommitted(t *testing.T) {
	t.Parallel()
	r := ScanResult{HasUncommitted: true}
	assert.True(t, r.IsUnfinished())
}

func TestIsUnfinished_Ahead(t *testing.T) {
	t.Parallel()
	r := ScanResult{AheadCount: 3}
	assert.True(t, r.IsUnfinished())
}

func TestIsUnfinished_Behind(t *testing.T) {
	t.Parallel()
	r := ScanResult{BehindCount: 5}
	assert.True(t, r.IsUnfinished())
}

func TestIsUnfinished_None(t *testing.T) {
	t.Parallel()
	r := ScanResult{}
	assert.False(t, r.IsUnfinished())
}

func TestIsUnfinished_AllCriteria(t *testing.T) {
	t.Parallel()
	table := []struct {
		name           string
		hasUncommitted bool
		ahead          int
		behind         int
		wantUnfinished bool
	}{
		{"uncommitted only", true, 0, 0, true},
		{"ahead only", false, 2, 0, true},
		{"behind only", false, 0, 3, true},
		{"all zero", false, 0, 0, false},
		{"all set", true, 1, 1, true},
	}
	for _, tc := range table {
		t.Run(tc.name, func(t *testing.T) {
			r := ScanResult{
				HasUncommitted: tc.hasUncommitted,
				AheadCount:     tc.ahead,
				BehindCount:    tc.behind,
			}
			assert.Equal(t, tc.wantUnfinished, r.IsUnfinished())
		})
	}
}

// ---- parseDiffShortstat -------------------------------------------------

func TestParseDiffShortstat(t *testing.T) {
	t.Parallel()
	t.Run("full stats", func(t *testing.T) {
		d := parseDiffShortstat("3 files changed, 142 insertions(+), 28 deletions(-)")
		assert.Equal(t, 3, d.Files)
		assert.Equal(t, 142, d.Insertions)
		assert.Equal(t, 28, d.Deletions)
	})

	t.Run("only insertions", func(t *testing.T) {
		d := parseDiffShortstat("1 file changed, 10 insertions(+)")
		assert.Equal(t, 1, d.Files)
		assert.Equal(t, 10, d.Insertions)
		assert.Equal(t, 0, d.Deletions)
	})

	t.Run("empty", func(t *testing.T) {
		d := parseDiffShortstat("")
		assert.Equal(t, 0, d.Files)
		assert.Equal(t, 0, d.Insertions)
		assert.Equal(t, 0, d.Deletions)
	})
}

// ---- SortByLastModified -------------------------------------------------

func TestSortByLastModified(t *testing.T) {
	t.Parallel()
	now := time.Now()
	results := []ScanResult{
		{Branch: "a", LastModified: now.Add(-5 * time.Minute)},
		{Branch: "b", LastModified: now.Add(-1 * time.Minute)},
		{Branch: "c", LastModified: now.Add(-3 * time.Minute)},
	}
	SortByLastModified(results)
	assert.Equal(t, "b", results[0].Branch, "most recent first")
	assert.Equal(t, "c", results[1].Branch)
	assert.Equal(t, "a", results[2].Branch)
}

func TestSortByLastModified_Stable(t *testing.T) {
	t.Parallel()
	now := time.Now()
	// Equal times — sort by RepoPath+Branch.
	results := []ScanResult{
		{RepoPath: "z", Branch: "a", LastModified: now},
		{RepoPath: "a", Branch: "b", LastModified: now},
	}
	SortByLastModified(results)
	// "a|b" < "z|a" lexicographically.
	assert.Equal(t, "b", results[0].Branch)
	assert.Equal(t, "a", results[1].Branch)
}

// ---- worktreeCache TTL --------------------------------------------------

func TestWorktreeCacheTTL(t *testing.T) {
	t.Parallel()
	c := &worktreeCache{ttl: 30 * time.Millisecond}
	r := ScanResult{Branch: "main", HasUncommitted: true}
	c.Set(r)

	got, ok := c.Get()
	require.True(t, ok, "should have fresh entry")
	assert.Equal(t, "main", got.Branch)

	// Wait for TTL to expire by polling until Get() returns false.
	if err := wait.WaitForCondition(func() bool {
		_, stillFresh := c.Get()
		return !stillFresh
	}, wait.WaitConfig{Timeout: 500 * time.Millisecond, PollInterval: 10 * time.Millisecond, Description: "cache TTL expiry"}); err != nil {
		t.Fatal("cache entry did not expire within timeout")
	}
	_, ok = c.Get()
	assert.False(t, ok, "should be expired")
}

func TestWorktreeCacheInvalidate(t *testing.T) {
	t.Parallel()
	c := &worktreeCache{ttl: time.Minute}
	c.Set(ScanResult{Branch: "feature"})
	c.Invalidate()
	_, ok := c.Get()
	assert.False(t, ok, "should be cleared after invalidate")
}

// TestGetOrCreateCache_UsesTickIntervalAsTTL verifies a new worktreeCache's TTL
// tracks the scanner's tickInterval rather than a fixed value. fsnotify already
// invalidates an entry the moment a real .git change lands (see fsnotifyLoop), so a
// TTL shorter than the backstop tick interval buys nothing -- the coordinator's tick
// would always find the entry "expired" and redo the full HasUncommitted() walk on
// every worktree, every tick, whether or not anything actually changed. This was a
// real regression: the TTL was left at a stale 30s constant after the ticker itself
// moved to 5 minutes.
func TestGetOrCreateCache_UsesTickIntervalAsTTL(t *testing.T) {
	t.Parallel()
	s := &Scanner{tickInterval: 7 * time.Minute}

	c := s.getOrCreateCache("/tmp/some-worktree")

	assert.Equal(t, 7*time.Minute, c.ttl, "cache TTL should match the scanner's tick interval")
}

// TestGetOrCreateCache_DoesNotRedoScan_When_WithinTickInterval is an end-to-end
// version of the TTL fix: a worktree scanned once should not be rescanned by a
// second scanRepo call that lands well within the tick interval, even though the
// old hardcoded 30s TTL would have already expired by then.
func TestGetOrCreateCache_DoesNotRedoScan_When_WithinTickInterval(t *testing.T) {
	t.Parallel()
	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: "/tmp/wt-1", Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), nil, reader)
	s.SetTickInterval(5 * time.Minute)

	s.scanRepo(context.Background(), "/tmp/repo-1", false)
	s.scanRepo(context.Background(), "/tmp/repo-1", false)

	assert.Equal(t, 1, reader.hasUncommittedCalls, "second scan within the tick interval should hit the cache, not recompute")
}

// fakeVCSReaderForCacheTest is a minimal VCSReader stub for cache-behavior tests
// that only need ListWorktrees/HasUncommitted to succeed and be countable.
type fakeVCSReaderForCacheTest struct {
	worktrees           []WorktreeInfo
	hasUncommittedCalls int
}

func (f *fakeVCSReaderForCacheTest) ListWorktrees(string) ([]WorktreeInfo, error) {
	return f.worktrees, nil
}
func (f *fakeVCSReaderForCacheTest) ResolveDefaultBranch(string) string { return "main" }
func (f *fakeVCSReaderForCacheTest) HasUncommitted(string) (bool, error) {
	f.hasUncommittedCalls++
	return false, nil
}
func (f *fakeVCSReaderForCacheTest) AheadBehind(context.Context, string, string) (int, int, error) {
	return 0, 0, nil
}
func (f *fakeVCSReaderForCacheTest) CommitMessages(context.Context, string, string, int) ([]string, error) {
	return nil, nil
}
func (f *fakeVCSReaderForCacheTest) DiffShortstat(string) (DiffStat, error) { return DiffStat{}, nil }

// TestScanner_hydrateCacheFromDisk_should_skipRescan_When_PersistedEntryIsFresh
// verifies a scan result persisted to the state store before the process
// restarted primes the in-memory cache, so the very first scan after startup
// doesn't recompute a worktree whose last scan is still within the TTL.
func TestScanner_hydrateCacheFromDisk_should_skipRescan_When_PersistedEntryIsFresh(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	require.NoError(t, store.SaveScanCache([]scanCacheEntry{
		{
			Result:   ScanResult{RepoPath: "/repo-x", Branch: "main", WorktreePath: "/repo-x/wt"},
			ScanTime: time.Now(), // fresh
		},
	}))

	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: "/repo-x/wt", Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(5 * time.Minute)

	s.hydrateCacheFromDisk()
	s.scanRepo(context.Background(), "/repo-x", false)

	assert.Equal(t, 0, reader.hasUncommittedCalls, "a fresh persisted entry should be used instead of rescanning")
}

// TestScanner_hydrateCacheFromDisk_should_rescan_When_PersistedEntryIsStale verifies
// a persisted entry older than the cache TTL is not restored, so a scan following a
// restart after a long downtime correctly recomputes rather than serving stale data.
func TestScanner_hydrateCacheFromDisk_should_rescan_When_PersistedEntryIsStale(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	require.NoError(t, store.SaveScanCache([]scanCacheEntry{
		{
			Result:   ScanResult{RepoPath: "/repo-y", Branch: "main", WorktreePath: "/repo-y/wt"},
			ScanTime: time.Now().Add(-10 * time.Minute), // older than the 5m TTL below
		},
	}))

	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: "/repo-y/wt", Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(5 * time.Minute)

	s.hydrateCacheFromDisk()
	s.scanRepo(context.Background(), "/repo-y", false)

	assert.Equal(t, 1, reader.hasUncommittedCalls, "a stale persisted entry should not suppress the first live scan")
}

// A restart with a fresh restored cache must still answer for the repo at once: skipping the scan
// leaves its results unpublished until the cache expires.
func TestScanner_AddRepo_should_AnswerAtOnce_When_RestoredCacheIsFresh(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	require.NoError(t, store.SaveScanCache([]scanCacheEntry{{
		Result:   ScanResult{RepoPath: "/repo-w", Branch: "main", WorktreePath: "/repo-w/wt", HasUncommitted: true},
		ScanTime: time.Now(),
	}}))
	reader := &fakeVCSReaderForCacheTest{worktrees: []WorktreeInfo{{Path: "/repo-w/wt", Branch: "main"}}}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); s.Wait() })
	s.Start(ctx)

	s.AddRepo("/repo-w")

	select {
	case <-s.ScanDone():
	case <-time.After(10 * time.Second):
		t.Fatal("the restored repo was never published")
	}
	require.Len(t, s.GetAllResults(), 1)
	assert.Zero(t, reader.hasUncommittedCalls, "the restored cache should still serve the scan")
}

// A repo that lists again after failing has no results stored until it publishes, so the snapshot
// must not turn final (and failure-free) in between.
func TestSnapshotCompletion_should_Wait_When_AFailedRepoListsAgainButHasNotPublished(t *testing.T) {
	t.Parallel()
	s := NewScannerWithReader(nil, nil, &fakeVCSReaderForCacheTest{})
	s.repoSet.Store("/repo-v", true)
	s.listFailed.Store("/repo-v", struct{}{})
	s.publishResults("/repo-v", nil)

	results := s.scanRepo(context.Background(), "/repo-v", false)
	_, _, final := s.SnapshotCompletion()
	assert.False(t, final)

	s.publishResults("/repo-v", results)
	_, failed, final := s.SnapshotCompletion()
	assert.True(t, final)
	assert.Empty(t, failed)
}

// One unanswered repo holds back every ScanCompleted, so a dropped task leaves the tab loading.
func TestAddRepo_should_QueueEveryRepo_When_ManyAreTracked(t *testing.T) {
	t.Parallel()
	s := NewScannerWithReader(nil, nil, &fakeVCSReaderForCacheTest{})

	for i := range 200 {
		s.AddRepo(fmt.Sprintf("/many/repo-%d", i))
	}

	assert.Len(t, s.scanQueue, 200)
}

func TestEnqueueAll_should_QueueUnansweredReposFirst(t *testing.T) {
	t.Parallel()
	s := NewScannerWithReader(nil, nil, &fakeVCSReaderForCacheTest{})
	s.scanQueue = make(chan scanTask, 1)
	for i := range 50 {
		repo := fmt.Sprintf("/order/answered-%d", i)
		s.repoSet.Store(repo, true)
		s.answered.Store(repo, struct{}{})
	}
	s.repoSet.Store("/order/waiting", true)

	s.enqueueAll(true)

	assert.Equal(t, "/order/waiting", (<-s.scanQueue).repoPath)
}

// A publish racing RemoveRepo can leave a mark behind; it must not answer for the re-added repo.
func TestAddRepo_should_StartUnanswered_When_NewlyAdded(t *testing.T) {
	t.Parallel()
	s := NewScannerWithReader(nil, nil, &fakeVCSReaderForCacheTest{})
	s.answered.Store("/readded", struct{}{})

	s.AddRepo("/readded")
	_, _, final := s.SnapshotCompletion()
	assert.False(t, final)

	s.publishResults("/readded", nil)
	s.AddRepo("/readded")
	_, _, final = s.SnapshotCompletion()
	assert.True(t, final, "adding a tracked repo again keeps its answer")
}

func TestRemoveRepo_should_ForgetTheRepoAnswerAndFailure(t *testing.T) {
	t.Parallel()
	s := NewScannerWithReader(nil, nil, &fakeVCSReaderForCacheTest{})
	s.repoSet.Store("/gone", true)
	s.answered.Store("/gone", struct{}{})
	s.listFailed.Store("/gone", struct{}{})

	s.RemoveRepo("/gone")

	_, answered := s.answered.Load("/gone")
	_, failed := s.listFailed.Load("/gone")
	assert.False(t, answered)
	assert.False(t, failed)
}

// cancelOnList cancels the scanner's context while the scan is listing worktrees.
type cancelOnList struct {
	fakeVCSReaderForCacheTest
	cancel context.CancelFunc
}

func (r *cancelOnList) ListWorktrees(string) ([]WorktreeInfo, error) {
	r.cancel()
	return nil, nil
}

func TestWorker_should_NotAnswerForARepo_When_ItsScanWasCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := NewScannerWithReader(nil, nil, &cancelOnList{cancel: cancel})
	s.repoSet.Store("/cancelled", true)
	s.scanQueue <- scanTask{repoPath: "/cancelled"}

	s.worker(ctx) // returns once ctx is cancelled

	_, _, final := s.SnapshotCompletion()
	assert.False(t, final)
}

// TestScanner_persistCacheToDisk_should_roundTrip_When_ScanCompletes verifies a live
// worktreeCache entry is snapshotted to the state store and comes back out via
// LoadScanCache with the same result and scan time. Uses a real temp dir as the
// worktree path since persistCacheToDisk now evicts entries for paths that don't
// exist on disk (see the eviction test below).
func TestScanner_persistCacheToDisk_should_roundTrip_When_ScanCompletes(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	wtPath := t.TempDir()
	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: wtPath, Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(5 * time.Minute)

	s.scanRepo(context.Background(), "/repo-z", false)
	s.persistCacheToDisk()

	loaded := store.LoadScanCache()
	require.Len(t, loaded, 1)
	assert.Equal(t, wtPath, loaded[0].Result.WorktreePath)
}

// TestScanner_persistCacheToDisk_should_evictEntry_When_WorktreeGoneFromDisk verifies
// a cache entry for a worktree that no longer exists on disk is dropped from both
// cacheStore and the persisted state, rather than accumulating forever across
// session/worktree churn (nothing else prunes cacheStore on arbitrary removal paths).
func TestScanner_persistCacheToDisk_should_evictEntry_When_WorktreeGoneFromDisk(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, &fakeVCSReaderForCacheTest{})
	s.SetTickInterval(5 * time.Minute)

	missingPath := filepath.Join(t.TempDir(), "deleted-worktree")
	c := s.getOrCreateCache(missingPath)
	c.Set(ScanResult{WorktreePath: missingPath, Branch: "main"})
	s.cacheDirty.Store(true)

	s.persistCacheToDisk()

	assert.Empty(t, store.LoadScanCache(), "entry for a nonexistent worktree path should not be persisted")
	_, stillCached := s.cacheStore.Load(missingPath)
	assert.False(t, stillCached, "entry for a nonexistent worktree path should be evicted from cacheStore")
}

// TestScanner_persistCacheToDisk_should_skipWrite_When_NotDirty verifies the
// periodic persist is a no-op when nothing has changed since the last one --
// an idle scanner shouldn't re-marshal and rewrite the whole state file forever.
func TestScanner_persistCacheToDisk_should_skipWrite_When_NotDirty(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	wtPath := t.TempDir()
	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: wtPath, Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(5 * time.Minute)

	s.scanRepo(context.Background(), "/repo-z", false)
	s.persistCacheToDisk() // first persist: writes and clears the dirty flag
	require.Len(t, store.LoadScanCache(), 1)

	// Overwrite the persisted state directly to prove a second, no-op persist
	// really is skipped rather than just writing the same content again.
	require.NoError(t, store.SaveScanCache(nil))
	s.persistCacheToDisk()

	assert.Empty(t, store.LoadScanCache(), "a persist with nothing new to write should not re-save the cache")
}

// TestScanner_Start_should_persistPeriodically_When_MaintenanceTickFires
// verifies SetMaintenanceTickInterval actually drives Start's background
// persist goroutine, not just the (already-covered) direct persistCacheToDisk
// call -- the round that introduced this setter never exercised Start()
// itself, so a broken wire-up (e.g. the goroutine reading the wrong field, or
// never reaching persistCacheToDisk on tick) would have shipped undetected.
func TestScanner_Start_should_persistPeriodically_When_MaintenanceTickFires(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	wtPath := t.TempDir()
	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: wtPath, Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(time.Hour) // keep the coordinator's own tick from interfering
	s.SetMaintenanceTickInterval(10 * time.Millisecond)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Start(ctx)

	// Dirty the cache directly (bypassing the coordinator) so the only thing
	// that can persist it is the maintenance tick this test is verifying.
	s.scanRepo(context.Background(), "/repo-tick", false)

	err := wait.WaitForCondition(func() bool {
		return len(store.LoadScanCache()) == 1
	}, wait.WaitConfig{Timeout: time.Second, PollInterval: 5 * time.Millisecond, Description: "maintenance tick persist"})
	require.NoError(t, err, "the maintenance ticker should have persisted the dirty cache entry")
	cancel()
	// The shutdown flush can still be writing into the store's TempDir; wait so
	// TempDir cleanup doesn't race it ("directory not empty").
	<-s.maintenanceDone
}

// TestScanner_Start_should_flushOnShutdown_When_ContextCancelled verifies the
// ctx.Done() branch flushes the scan cache immediately rather than only on
// the next tick -- with a maintenance interval far longer than the test, the
// periodic tick can't be what persists the entry, so a passing assertion
// here can only be explained by the shutdown flush actually running.
func TestScanner_Start_should_flushOnShutdown_When_ContextCancelled(t *testing.T) {
	t.Parallel()
	store, _ := newTestStateStore(t)
	wtPath := t.TempDir()
	reader := &fakeVCSReaderForCacheTest{
		worktrees: []WorktreeInfo{{Path: wtPath, Branch: "main"}},
	}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), store, reader)
	s.SetTickInterval(time.Hour)
	s.SetMaintenanceTickInterval(time.Hour) // long enough that only the shutdown flush can fire in this test

	ctx, cancel := context.WithCancel(context.Background())
	s.Start(ctx)

	s.scanRepo(context.Background(), "/repo-shutdown", false)
	require.Empty(t, store.LoadScanCache(), "sanity: nothing persisted yet before shutdown")

	cancel()

	err := wait.WaitForCondition(func() bool {
		return len(store.LoadScanCache()) == 1
	}, wait.WaitConfig{Timeout: time.Second, PollInterval: 5 * time.Millisecond, Description: "shutdown flush persist"})
	require.NoError(t, err, "cancelling ctx should trigger an immediate final persist")
	<-s.maintenanceDone
}

// ---- Circuit breaker ----------------------------------------------------

func TestCircuitBreaker_BackoffAfterThreeTimeouts(t *testing.T) {
	t.Parallel()
	s := &Scanner{}
	repoPath := "/tmp/test-repo"

	assert.True(t, s.shouldScan(repoPath))

	s.recordTimeout(repoPath)
	s.recordTimeout(repoPath)
	assert.True(t, s.shouldScan(repoPath), "two timeouts should not trigger backoff")

	s.recordTimeout(repoPath)
	assert.False(t, s.shouldScan(repoPath), "three timeouts should trigger backoff")
}

func TestCircuitBreaker_ResetOnSuccess(t *testing.T) {
	t.Parallel()
	s := &Scanner{}
	repoPath := "/tmp/test-repo-2"

	s.recordTimeout(repoPath)
	s.recordTimeout(repoPath)
	s.recordTimeout(repoPath)
	require.False(t, s.shouldScan(repoPath))

	s.resetBreaker(repoPath)
	assert.True(t, s.shouldScan(repoPath), "should allow scan after reset")
}

// ---- removeStaleResult ---------------------------------------------------

// staleTestReader lets a single worktree flip from dirty to clean between
// two scanRepo calls, simulating "the only uncommitted file was deleted".
type staleTestReader struct {
	worktreePath   string
	hasUncommitted bool
}

func (r *staleTestReader) ListWorktrees(repoPath string) ([]WorktreeInfo, error) {
	return []WorktreeInfo{{Path: r.worktreePath, Branch: "feature-x"}}, nil
}
func (r *staleTestReader) ResolveDefaultBranch(repoPath string) string { return "" }
func (r *staleTestReader) HasUncommitted(worktreePath string) (bool, error) {
	return r.hasUncommitted, nil
}
func (r *staleTestReader) AheadBehind(_ context.Context, worktreePath, base string) (int, int, error) {
	return 0, 0, nil
}
func (r *staleTestReader) CommitMessages(_ context.Context, worktreePath, base string, max int) ([]string, error) {
	return nil, nil
}
func (r *staleTestReader) DiffShortstat(worktreePath string) (DiffStat, error) {
	return DiffStat{}, nil
}

func TestScanRepo_RemovesStaleResultWhenWorktreeBecomesClean(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	reader := &staleTestReader{worktreePath: repoPath, hasUncommitted: true}
	bus := pkgevents.NewEventBus(10)
	s := NewScannerWithReader(bus, nil, reader)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sub, _ := bus.Subscribe(ctx)

	// First scan: dirty worktree is stored as an unfinished result.
	results := s.scanRepo(context.Background(), repoPath, false)
	require.Len(t, results, 1)
	s.publishResults(repoPath, results)
	key := repoPath + "|feature-x"
	_, ok := s.resultStore.Load(key)
	require.True(t, ok, "dirty result should be stored")

	// Drain events from the first scan (work_updated + scan_completed) so
	// only the removal event is left to observe below.
	drain := true
	for drain {
		select {
		case <-sub:
		default:
			drain = false
		}
	}

	// The worktree goes clean (e.g. the uncommitted file was deleted).
	reader.hasUncommitted = false
	s.InvalidateCache(repoPath)

	results = s.scanRepo(context.Background(), repoPath, false)
	assert.Empty(t, results, "clean worktree should not be returned")

	_, ok = s.resultStore.Load(key)
	assert.False(t, ok, "stale result should be removed from resultStore")

	select {
	case evt := <-sub:
		assert.Equal(t, EventUnfinishedWorkRemoved, evt.Type)
		assert.Equal(t, key, evt.Context)
	case <-time.After(time.Second):
		t.Fatal("expected EventUnfinishedWorkRemoved to be published")
	}
}

// TestScanRepo_ForceBypassesPerWorktreeCache guards against a regression where
// force=true bypassed EnqueueRepo's repo-level TTL gate but scanWorktree kept
// reading its own independent per-worktree cache anyway — leaving a
// user-triggered scan (Refresh button) queued but still returning stale data.
func TestScanRepo_ForceBypassesPerWorktreeCache(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	reader := &staleTestReader{worktreePath: repoPath, hasUncommitted: true}
	s := NewScannerWithReader(pkgevents.NewEventBus(10), nil, reader)

	results := s.scanRepo(context.Background(), repoPath, false)
	require.Len(t, results, 1)
	require.True(t, results[0].HasUncommitted)

	// Underlying state changes, but the per-worktree cache is still warm —
	// an unforced scan must keep returning the stale (dirty) cached entry.
	reader.hasUncommitted = false
	results = s.scanRepo(context.Background(), repoPath, false)
	require.Len(t, results, 1, "unforced scan should return the stale cached (still-dirty) entry")
	assert.True(t, results[0].HasUncommitted)

	// A forced scan must bypass the cache and observe the real clean state
	// (and refresh the cache to match).
	results = s.scanRepo(context.Background(), repoPath, true)
	require.Empty(t, results, "forced scan should re-read live state, which is now clean")

	// Flip back to dirty: an unforced scan should still return the
	// now-stale clean cache entry the forced call above just wrote.
	reader.hasUncommitted = true
	results = s.scanRepo(context.Background(), repoPath, false)
	require.Empty(t, results, "unforced scan should still return the stale clean cache entry")

	results = s.scanRepo(context.Background(), repoPath, true)
	require.Len(t, results, 1, "forced scan must bypass the per-worktree cache and observe the new dirty state")
	assert.True(t, results[0].HasUncommitted)
}

// TestNewScannerWithReader_RegistersGoGitVCSReaderForDebugSnapshot asserts
// that constructing a Scanner with a real *GoGitVCSReader registers it as
// currentReader, so the process-wide /debug/blob-cache endpoint (see
// profiling.StartProfiling) can reach its BlobCacheStats without the
// profiling server needing a reference at startup (it starts before the
// scanner exists — see main.go).
func TestNewScannerWithReader_RegistersGoGitVCSReaderForDebugSnapshot(t *testing.T) {
	reader := &GoGitVCSReader{}
	bus := pkgevents.NewEventBus(10)
	NewScannerWithReader(bus, nil, reader)

	// Bump this specific reader's counters directly (white-box) and confirm
	// the package-level snapshot reflects THIS reader, not some other one a
	// prior test may have registered.
	reader.blobCacheHits = 3
	reader.blobCacheMisses = 1
	reader.blobCacheMissNanos = int64(10 * time.Millisecond)

	stats := BlobCacheStatsSnapshot()
	assert.Equal(t, int64(3), stats.Hits)
	assert.Equal(t, int64(1), stats.Misses)
	assert.Equal(t, 10*time.Millisecond, stats.EstimatedTimeSaved/3)

	// A fake VCSReader (not *GoGitVCSReader) must NOT overwrite the
	// registration — the debug endpoint should keep pointing at a real
	// reader instead of silently going stale/zero.
	NewScannerWithReader(bus, nil, &staleTestReader{})
	stats = BlobCacheStatsSnapshot()
	assert.Equal(t, int64(3), stats.Hits, "registering a fake reader must not clear the real one's snapshot")
}
