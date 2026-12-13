package unfinished

// Tests for the event-driven (fsnotify) scanning added to Scanner, and for
// the memory-pressure graceful-degradation skip added to EnqueueRepo.

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/testutil/wait"
)

// ---- nil-safe fallback (fsnotify unavailable) -----------------------------

func TestScanner_AddRepoRemoveRepo_should_notPanic_When_FsWatcherNil(t *testing.T) {
	t.Parallel()
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	require.Nil(t, s.fsWatcher)

	assert.NotPanics(t, func() {
		s.AddRepo("/tmp/some-repo")
		s.RemoveRepo("/tmp/some-repo")
	})
}

// ---- fsnotify registration wiring ------------------------------------------

func newRepoWithGitDir(t *testing.T) string {
	t.Helper()
	repoPath := t.TempDir()
	gitDir := filepath.Join(repoPath, ".git")
	require.NoError(t, os.Mkdir(gitDir, 0o755))
	return repoPath
}

func TestScanner_watchRepo_should_registerGitDirWithWatcher_When_FsWatcherPresent(t *testing.T) {
	t.Parallel()
	w, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })

	s := &Scanner{scanQueue: make(chan scanTask, 50), fsWatcher: w}
	repoPath := newRepoWithGitDir(t)

	s.watchRepo(repoPath)

	assert.Contains(t, w.WatchList(), filepath.Join(repoPath, ".git"))
}

func TestScanner_unwatchRepo_should_removeGitDirFromWatcher_When_Called(t *testing.T) {
	t.Parallel()
	w, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })

	s := &Scanner{scanQueue: make(chan scanTask, 50), fsWatcher: w}
	repoPath := newRepoWithGitDir(t)

	s.watchRepo(repoPath)
	require.Contains(t, w.WatchList(), filepath.Join(repoPath, ".git"))

	s.unwatchRepo(repoPath)
	assert.NotContains(t, w.WatchList(), filepath.Join(repoPath, ".git"))
}

func TestScanner_AddRepo_should_registerFsnotifyWatch_When_FsWatcherPresent(t *testing.T) {
	t.Parallel()
	w, err := fsnotify.NewWatcher()
	require.NoError(t, err)
	t.Cleanup(func() { _ = w.Close() })

	s := &Scanner{scanQueue: make(chan scanTask, 50), fsWatcher: w}
	repoPath := newRepoWithGitDir(t)

	s.AddRepo(repoPath)

	assert.Contains(t, w.WatchList(), filepath.Join(repoPath, ".git"))
}

// ---- end-to-end: a real .git write triggers a targeted rescan -------------

func TestScanner_fsnotifyLoop_should_enqueueTargetedRescan_When_GitDirFileWritten(t *testing.T) {
	t.Parallel()
	w, err := fsnotify.NewWatcher()
	require.NoError(t, err)

	s := &Scanner{
		scanQueue: make(chan scanTask, 50),
		fsWatcher: w,
	}
	repoPath := newRepoWithGitDir(t)
	s.watchRepo(repoPath)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go s.fsnotifyLoop(ctx)

	// Simulate a real git operation touching .git/HEAD.
	headPath := filepath.Join(repoPath, ".git", "HEAD")
	require.NoError(t, os.WriteFile(headPath, []byte("ref: refs/heads/main\n"), 0o644))

	err = wait.WaitForCondition(func() bool {
		select {
		case task := <-s.scanQueue:
			return task.repoPath == repoPath
		default:
			return false
		}
	}, wait.FastWaitConfig())
	assert.NoError(t, err, "expected a scanTask for %s to be enqueued after a .git write", repoPath)
}

// ---- memory-pressure graceful degradation in EnqueueRepo -------------------

func TestEnqueueRepo_should_skipScan_When_UnderSeverePressure(t *testing.T) {
	withHeapInUse(t, severeMemoryPressureThreshold+1)

	s := &Scanner{
		scanQueue: make(chan scanTask, 50),
		reader:    &GoGitVCSReader{},
	}

	s.EnqueueRepo("/tmp/some-repo")

	select {
	case task := <-s.scanQueue:
		t.Fatalf("expected no scan to be enqueued under severe pressure, got %+v", task)
	default:
	}
	assert.True(t, s.severePressureWarned.Load(), "expected the pressure warning flag to be set")
}

func TestEnqueueRepo_should_scanNormally_When_NoPressure(t *testing.T) {
	withHeapInUse(t, 1*1024*1024*1024) // well below highMemoryPressureThreshold

	s := &Scanner{
		scanQueue: make(chan scanTask, 50),
		reader:    &GoGitVCSReader{},
	}

	s.EnqueueRepo("/tmp/some-repo")

	select {
	case task := <-s.scanQueue:
		assert.Equal(t, "/tmp/some-repo", task.repoPath)
	case <-time.After(time.Second):
		t.Fatal("expected a scan task to be enqueued when not under pressure")
	}
	assert.False(t, s.severePressureWarned.Load())
}

func TestEnqueueRepo_should_clearWarningFlag_When_PressureSubsides(t *testing.T) {
	s := &Scanner{
		scanQueue: make(chan scanTask, 50),
		reader:    &GoGitVCSReader{},
	}

	withHeapInUse(t, severeMemoryPressureThreshold+1)
	s.EnqueueRepo("/tmp/repo-a")
	require.True(t, s.severePressureWarned.Load())

	withHeapInUse(t, 1*1024*1024*1024)
	s.EnqueueRepo("/tmp/repo-b")
	assert.False(t, s.severePressureWarned.Load(), "expected the warning flag to clear once pressure subsides")
}

// --- BUG-034: repo removal never fires on session/worktree cleanup ---------

// TestScanner_forgetSessionRepo_should_removeRepo_When_NoOtherSessionReferencesIt
// is the direct regression test for BUG-034's EventSessionDeleted handling: a
// repo auto-spidered from a session must stop being watched once that
// session is deleted and nothing else still points at the same repo root.
func TestScanner_forgetSessionRepo_should_removeRepo_When_NoOtherSessionReferencesIt(t *testing.T) {
	t.Parallel()
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	s.sessionRepos.Store("session-uuid-1", "/repo/a")
	s.repoSet.Store("/repo/a", true)

	s.forgetSessionRepo("session-uuid-1")

	_, stillTracked := s.repoSet.Load("/repo/a")
	assert.False(t, stillTracked, "repo must be removed once its only owning session is gone")
	_, stillMapped := s.sessionRepos.Load("session-uuid-1")
	assert.False(t, stillMapped, "the session->repo mapping itself must be forgotten")
}

// TestScanner_forgetSessionRepo_should_keepRepo_When_AnotherSessionStillReferencesIt
// verifies two sessions sharing one repo root (e.g. two non-worktree sessions
// in the same project) don't have scanning cut out from under the surviving
// one when only one of them is deleted.
func TestScanner_forgetSessionRepo_should_keepRepo_When_AnotherSessionStillReferencesIt(t *testing.T) {
	t.Parallel()
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	s.sessionRepos.Store("session-uuid-1", "/repo/shared")
	s.sessionRepos.Store("session-uuid-2", "/repo/shared")
	s.repoSet.Store("/repo/shared", true)

	s.forgetSessionRepo("session-uuid-1")

	_, stillTracked := s.repoSet.Load("/repo/shared")
	assert.True(t, stillTracked, "repo must stay watched while another session still references it")
	_, session2StillMapped := s.sessionRepos.Load("session-uuid-2")
	assert.True(t, session2StillMapped)
}

// TestScanner_forgetSessionRepo_should_beNoOp_When_SessionNeverTracked verifies
// a delete event for a session that was never auto-spidered (e.g. auto-spider
// was disabled, or it's a pinned repo with no session at all) doesn't panic
// or otherwise misbehave.
func TestScanner_forgetSessionRepo_should_beNoOp_When_SessionNeverTracked(t *testing.T) {
	t.Parallel()
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	assert.NotPanics(t, func() {
		s.forgetSessionRepo("never-seen-uuid")
		s.forgetSessionRepo("")
	})
}

// TestScanner_subscribeToSessionEvents_should_removeRepo_When_SessionDeletedEventReceived
// is the end-to-end version: a real EventSessionDeleted published on the
// event bus (the shape server/services/session_service.go's DeleteSession
// actually publishes — Session nil, SessionID set) must reach
// subscribeToSessionEvents and remove the repo, exactly mirroring how
// EventSessionCreated already adds one.
func TestScanner_subscribeToSessionEvents_should_removeRepo_When_SessionDeletedEventReceived(t *testing.T) {
	t.Parallel()
	bus := pkgevents.NewEventBus(4)
	s := &Scanner{scanQueue: make(chan scanTask, 50), eventBus: bus}
	s.autoSpiderEnabled.Store(true)

	repoPath := newRepoWithGitDir(t)

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go s.subscribeToSessionEvents(ctx)

	// Wait for the subscription to actually register before publishing —
	// otherwise the first Publish can race the goroutine's Subscribe call and
	// be missed entirely (this is a live pub/sub, not a durable queue).
	err := wait.WaitForCondition(func() bool {
		return bus.SubscriberCount() > 0
	}, wait.FastWaitConfig())
	require.NoError(t, err, "expected subscribeToSessionEvents to register a subscriber")

	bus.Publish(&pkgevents.Event{
		Type:    pkgevents.EventSessionCreated,
		Session: instance.NewWithData(fields.Data{UUID: "session-uuid-1", Title: "test-session", Path: repoPath}),
	})
	err = wait.WaitForCondition(func() bool {
		_, ok := s.repoSet.Load(repoPath)
		return ok
	}, wait.FastWaitConfig())
	require.NoError(t, err, "expected repo to be added after SessionCreated")

	bus.Publish(&pkgevents.Event{
		Type:      pkgevents.EventSessionDeleted,
		SessionID: "session-uuid-1",
	})
	err = wait.WaitForCondition(func() bool {
		_, ok := s.repoSet.Load(repoPath)
		return !ok
	}, wait.FastWaitConfig())
	assert.NoError(t, err, "expected repo to be removed after SessionDeleted")
}

// --- BUG-034: pruneMissingRepos self-pruning backstop -----------------------

// TestScanner_pruneMissingRepos_should_removeRepo_When_PathNoLongerExists is
// the backstop's own regression test: any repo whose path has been deleted
// from disk (by any cleanup path, present or future — not just the explicit
// RemoveRepo call sites) must eventually be dropped from the watch set.
func TestScanner_pruneMissingRepos_should_removeRepo_When_PathNoLongerExists(t *testing.T) {
	orig := pruneRepoInterval
	pruneRepoInterval = 10 * time.Millisecond
	t.Cleanup(func() { pruneRepoInterval = orig })

	dir := t.TempDir()
	goneRepo := filepath.Join(dir, "gone")
	require.NoError(t, os.Mkdir(goneRepo, 0o755))

	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	s.repoSet.Store(goneRepo, true)

	require.NoError(t, os.RemoveAll(goneRepo))

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go s.pruneMissingRepos(ctx)

	err := wait.WaitForCondition(func() bool {
		_, ok := s.repoSet.Load(goneRepo)
		return !ok
	}, wait.FastWaitConfig())
	assert.NoError(t, err, "expected the missing repo to be pruned")
}

// TestScanner_pruneMissingRepos_should_keepRepo_When_PathStillExists verifies
// the backstop doesn't over-trigger — a repo whose directory is still present
// must not be removed just because a prune tick fired.
func TestScanner_pruneMissingRepos_should_keepRepo_When_PathStillExists(t *testing.T) {
	orig := pruneRepoInterval
	pruneRepoInterval = 10 * time.Millisecond
	t.Cleanup(func() { pruneRepoInterval = orig })

	repoPath := newRepoWithGitDir(t)

	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	s.repoSet.Store(repoPath, true)

	ctx, cancel := context.WithCancel(context.Background())
	go s.pruneMissingRepos(ctx)

	// A few 10ms prune ticks fire during this window; the repo must stay tracked throughout.
	require.Never(t, func() bool {
		_, tracked := s.repoSet.Load(repoPath)
		return !tracked
	}, 50*time.Millisecond, 5*time.Millisecond, "an existing repo must survive prune ticks")
	cancel()
}

// ---- .git event filtering, scoping and debouncing --------------------------

func TestClassifyGitEvent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name         string
		wantScope    gitEventScope
		wantRelevant bool
	}{
		{"index.lock", gitEventRepoRoot, false},
		{"HEAD.lock", gitEventRepoRoot, false},
		{"config.lock", gitEventRepoRoot, false},
		{"packed-refs.lock", gitEventRepoRoot, false},
		{"next-index-72027.lock", gitEventRepoRoot, false},
		{".watchman-cookie-host-1-2", gitEventRepoRoot, false},
		{"index", gitEventRepoRoot, true},
		{"config", gitEventRepoRoot, true},
		{"MERGE_RR", gitEventRepoRoot, true},
		{"HEAD", gitEventAllWorktrees, true},
		{"COMMIT_EDITMSG", gitEventAllWorktrees, true},
		{"FETCH_HEAD", gitEventAllWorktrees, true},
		{"packed-refs", gitEventAllWorktrees, true},
	}
	for _, tt := range tests {
		scope, relevant := classifyGitEvent(tt.name)
		assert.Equal(t, tt.wantRelevant, relevant, tt.name)
		if tt.wantRelevant {
			assert.Equal(t, tt.wantScope, scope, tt.name)
		}
	}
}

func newScannerWithFreshWorktrees(repo string, worktrees ...string) *Scanner {
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	for _, wt := range worktrees {
		s.cacheStore.Store(wt, &worktreeCache{ttl: time.Hour})
		s.indexRepoWorktree(repo, wt)
		c, _ := s.cacheStore.Load(wt)
		c.(*worktreeCache).Set(ScanResult{WorktreePath: wt})
	}
	return s
}

func freshWorktrees(s *Scanner, worktrees ...string) []bool {
	out := make([]bool, len(worktrees))
	for i, wt := range worktrees {
		c, _ := s.cacheStore.Load(wt)
		_, out[i] = c.(*worktreeCache).Get()
	}
	return out
}

func TestScanner_scheduleGitEvent_should_scopeInvalidation_ByEventKind(t *testing.T) {
	t.Parallel()
	repo, linked := "/r/repo", "/r/linked"
	s := newScannerWithFreshWorktrees(repo, repo, linked)

	s.scheduleGitEvent(context.Background(), repo, gitEventRepoRoot)
	assert.Equal(t, []bool{false, true}, freshWorktrees(s, repo, linked), "index-style event must leave linked worktrees cached")

	s.scheduleGitEvent(context.Background(), repo, gitEventAllWorktrees)
	assert.Equal(t, []bool{false, false}, freshWorktrees(s, repo, linked), "HEAD/FETCH_HEAD-style event invalidates every worktree")
}

func TestScanner_scheduleGitEvent_should_coalesceBurst_When_DebounceSet(t *testing.T) {
	t.Parallel()
	repo := "/r/repo"
	s := newScannerWithFreshWorktrees(repo, repo)
	s.fsDebounce = time.Hour // never fires: assert only the coalescing state

	for i := 0; i < 10; i++ {
		s.scheduleGitEvent(context.Background(), repo, gitEventRepoRoot)
	}
	s.scheduleGitEvent(context.Background(), repo, gitEventAllWorktrees)

	assert.Equal(t, []bool{true}, freshWorktrees(s, repo), "nothing is invalidated before the debounce elapses")
	assert.Empty(t, s.scanQueue)
	s.fsMu.Lock()
	widest, armed := s.fsPending[repo]
	s.fsMu.Unlock()
	require.True(t, armed)
	assert.Equal(t, gitEventAllWorktrees, widest, "burst keeps the widest scope")
}

func TestScanner_scheduleGitEvent_should_flushOnce_When_DebounceElapses(t *testing.T) {
	t.Parallel()
	repo := "/r/repo"
	s := newScannerWithFreshWorktrees(repo, repo)
	s.fsDebounce = 5 * time.Millisecond

	s.scheduleGitEvent(context.Background(), repo, gitEventRepoRoot)

	err := wait.WaitForCondition(func() bool { return len(s.scanQueue) == 1 }, wait.FastWaitConfig())
	require.NoError(t, err, "expected exactly one rescan after the debounce")
	assert.Equal(t, []bool{false}, freshWorktrees(s, repo))
	s.fsMu.Lock()
	_, pending := s.fsPending[repo]
	s.fsMu.Unlock()
	assert.False(t, pending, "pending marker must clear so the next burst re-arms")
}

// ---- working-tree watcher (darwin FSEvents) ---------------------------------

type fakeTreeWatcher struct{ added, removed []string }

func (f *fakeTreeWatcher) Add(r string) error { f.added = append(f.added, r); return nil }
func (f *fakeTreeWatcher) Remove(r string)    { f.removed = append(f.removed, r) }
func (f *fakeTreeWatcher) Close()             {}

func TestScanner_backstopInterval_should_stretchTwofold_When_TreeWatcherActive(t *testing.T) {
	t.Parallel()
	s := &Scanner{tickInterval: time.Minute}
	assert.Equal(t, time.Minute, s.backstopInterval())

	s.treeWatch = &fakeTreeWatcher{}
	assert.Equal(t, 2*time.Minute, s.backstopInterval())
}

func TestScanner_watchRepo_should_registerWithTreeWatcher_When_Present(t *testing.T) {
	t.Parallel()
	fw := &fakeTreeWatcher{}
	s := &Scanner{scanQueue: make(chan scanTask, 50), treeWatch: fw}

	s.watchRepo("/r/repo")
	s.unwatchRepo("/r/repo")

	assert.Equal(t, []string{"/r/repo"}, fw.added)
	assert.Equal(t, []string{"/r/repo"}, fw.removed)
}

// A tree event must reach the scan queue via the debounce path alone, far
// sooner than even the unstretched backstop tick, so lengthening the tick 2x
// cannot add change-detection latency.
func TestScanner_treeChange_should_enqueueBeforeBackstopTick_When_TreeWatcherActive(t *testing.T) {
	t.Parallel()
	repo := "/r/repo"
	s := newScannerWithFreshWorktrees(repo, repo)
	s.tickInterval = time.Hour
	s.treeWatch = &fakeTreeWatcher{}
	s.fsDebounce = 5 * time.Millisecond
	require.Equal(t, 2*time.Hour, s.backstopInterval())

	start := time.Now()
	s.scheduleGitEvent(context.Background(), repo, gitEventRepoRoot) // what the watcher callback does
	err := wait.WaitForCondition(func() bool { return len(s.scanQueue) == 1 }, wait.FastWaitConfig())
	require.NoError(t, err)
	assert.Less(t, time.Since(start), time.Minute)
}

func TestScanner_startTreeWatch_should_watchReposAddedBeforeStart(t *testing.T) {
	t.Parallel()
	fw := &fakeTreeWatcher{}
	s := &Scanner{scanQueue: make(chan scanTask, 50)}
	s.repoSet.Store("/r/early", true)

	s.installTreeWatcher(context.Background(), fw)

	assert.Equal(t, []string{"/r/early"}, fw.added)
	assert.Equal(t, 2*time.Minute, func() time.Duration { s.tickInterval = time.Minute; return s.backstopInterval() }())
}

// A tree event must mark DirtyGen synchronously, before the debounce flush, so a
// scan_skip clean verdict cannot be served after it.
func TestScanner_onTreeChange_should_forceFullWalkImmediately_When_DebounceStillPending(t *testing.T) {
	t.Parallel()
	_, dir := trackedRepo(t, map[string]string{"a.txt": "a\n"})
	g, _ := dirtyGenReader()
	g.ArmDirty(dir)
	rescan(t, g, dir)
	rescan(t, g, dir)
	require.False(t, g.dirtyGenFor(dir).Peek().FullWalk, "precondition: armed and clean, caches trusted")

	s := &Scanner{scanQueue: make(chan scanTask, 50), reader: g, fsDebounce: time.Hour}
	s.onTreeChange(context.Background(), dir, gitEventRepoRoot)

	assert.Empty(t, s.scanQueue, "the debounced flush has not fired")
	dec := g.dirtyGenFor(dir).Peek()
	assert.True(t, dec.FullWalk || dec.DirtyHint, "tree event invalidated the clean verdict before the debounce elapsed")

	decodes := g.ScanSkipStats().IndexDecodes
	rescan(t, g, dir)
	assert.Greater(t, g.ScanSkipStats().IndexDecodes, decodes, "the next scan refreshed the index cache instead of trusting it")
}

func TestScanner_onTreeChange_should_overflowEveryWorktree_When_ScopeIsAll(t *testing.T) {
	t.Parallel()
	_, repo := trackedRepo(t, map[string]string{"a.txt": "a\n"})
	_, linked := trackedRepo(t, map[string]string{"b.txt": "b\n"})
	g, _ := dirtyGenReader()
	g.ArmDirty(repo)
	g.ArmDirty(linked)
	rescan(t, g, repo)
	rescan(t, g, linked)

	s := &Scanner{scanQueue: make(chan scanTask, 50), reader: g, fsDebounce: time.Hour}
	s.indexRepoWorktree(repo, linked)
	s.onTreeChange(context.Background(), repo, gitEventAllWorktrees)

	assert.True(t, g.dirtyGenFor(repo).Peek().FullWalk)
	assert.True(t, g.dirtyGenFor(linked).Peek().FullWalk)
}
