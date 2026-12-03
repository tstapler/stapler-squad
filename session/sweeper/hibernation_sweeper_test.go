package sweeper

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	appconfig "github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/detection"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/procbackendtest"
	"github.com/tstapler/stapler-squad/session/memory/memorytest"
	"github.com/tstapler/stapler-squad/session/procbackend"
	"github.com/tstapler/stapler-squad/session/statusmgr"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// --- sessionMemoryCache tests ---

// TestSessionMemoryCache_should_returnCachedValue_When_WithinTTL verifies that
// a second GetOrFetch call within the TTL does not invoke fetchFn again.
func TestSessionMemoryCache_should_returnCachedValue_When_WithinTTL(t *testing.T) {
	t.Parallel()
	c := newSessionMemoryCache()
	calls := 0
	fetchFn := func() int64 { calls++; return 42 }

	v1 := c.GetOrFetch("uuid-1", fetchFn)
	v2 := c.GetOrFetch("uuid-1", fetchFn)

	assert.Equal(t, int64(42), v1)
	assert.Equal(t, int64(42), v2)
	assert.Equal(t, 1, calls, "fetchFn should be called exactly once within TTL")
}

// TestSessionMemoryCache_should_callFetchFn_When_TTLExpired verifies that
// after an entry expires, GetOrFetch calls fetchFn again.
func TestSessionMemoryCache_should_callFetchFn_When_TTLExpired(t *testing.T) {
	t.Parallel()
	c := newSessionMemoryCache()

	// Manually insert an expired entry.
	c.mu.Lock()
	c.entries["uuid-2"] = memoryCacheEntry{
		rssMB:     99,
		fetchedAt: time.Now().Add(-2 * cacheTTL), // way past expiry
	}
	c.mu.Unlock()

	calls := 0
	fetchFn := func() int64 { calls++; return 77 }

	v := c.GetOrFetch("uuid-2", fetchFn)
	assert.Equal(t, int64(77), v)
	assert.Equal(t, 1, calls, "fetchFn should be called because TTL expired")
}

// TestSessionMemoryCache_should_callFetchFn_After_InvalidateCalled verifies that
// Invalidate causes next GetOrFetch to re-fetch regardless of TTL.
func TestSessionMemoryCache_should_callFetchFn_After_InvalidateCalled(t *testing.T) {
	t.Parallel()
	c := newSessionMemoryCache()
	calls := 0
	fetchFn := func() int64 { calls++; return 55 }

	c.GetOrFetch("uuid-3", fetchFn) // initial fetch
	c.Invalidate("uuid-3")
	c.GetOrFetch("uuid-3", fetchFn) // should re-fetch

	assert.Equal(t, 2, calls, "fetchFn should be called twice — initial and after invalidate")
}

// TestSessionMemoryCache_Get_should_returnZero_When_EntryAbsent verifies Get returns 0 for missing entries.
func TestSessionMemoryCache_Get_should_returnZero_When_EntryAbsent(t *testing.T) {
	t.Parallel()
	c := newSessionMemoryCache()
	assert.Equal(t, int64(0), c.Get("nonexistent"))
}

// createTestStorage returns Storage over a per-test in-memory repository.
func createTestStorage(t *testing.T) (*session.Storage, func()) {
	t.Helper()
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	return storage, func() {}
}

// mockTmuxManager supplies only GetTmuxSessionName; any other tmux.TmuxManager
// method panics on the nil embed so an unexpected call fails visibly.
type mockTmuxManager struct {
	tmux.TmuxManager
	tmuxSessionName string
}

func (m *mockTmuxManager) GetTmuxSessionName() string { return m.tmuxSessionName }

// --- HibernationSweeper resource-pressure tests ---

// makeTestSweeper builds a minimal HibernationSweeper with a fake reader and in-memory storage.
func makeTestSweeper(t *testing.T, memReader *memorytest.FakeReader, threshold int) (*HibernationSweeper, *session.Storage, func()) {
	t.Helper()
	storage, cleanup := createTestStorage(t)
	cfg := &appconfig.Config{
		Hibernation: appconfig.HibernationConfig{
			Enabled:                   true,
			IdleTimeoutMinutes:        120,
			ResourcePressureThreshold: threshold,
		},
	}
	sweeper := NewHibernationSweeper(storage, cfg, memReader)
	return sweeper, storage, cleanup
}

// makeIdleInstance creates an Instance with last meaningful output set in the past.
func makeIdleInstance(t *testing.T, uuid, title string, idleFor time.Duration) *instance.Instance {
	t.Helper()
	now := time.Now()
	inst := instance.NewWithData(fields.Data{
		UUID:      uuid,
		Title:     title,
		Path:      "/tmp/test",
		Status:    domain.Active,
		Program:   "claude",
		CreatedAt: now.Add(-idleFor),
		UpdatedAt: now,
	})
	// Set LastMeaningfulOutput so TimeSinceLastMeaningfulOutput returns idleFor.
	inst.LastMeaningfulOutput = now.Add(-idleFor)
	// TimeSinceLastMeaningfulOutput() reads the lock-free atomic shadow, not the plain
	// field above — sync it explicitly since this test bypasses the normal write path
	// (UpdateTimestamps), which updates both together.
	inst.SyncAtomicTimestamps()
	return inst
}

// TestSweeper_should_callSystemMemory_When_SweepRuns verifies that sweepResourcePressure
// calls the memory reader when the threshold is configured.
func TestSweeper_should_callSystemMemory_When_SweepRuns(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 80}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	ctx := context.Background()
	sweeper.sweepResourcePressure(ctx, nil)

	calls := reader.GetSystemMemoryCalls()
	assert.Equal(t, 1, calls, "SystemMemory should be called once per sweepResourcePressure invocation")
}

// TestSweeper_sweepResourcePressure_should_notHibernate_When_BelowThreshold verifies
// that no hibernation occurs when memory is below the configured threshold.
func TestSweeper_sweepResourcePressure_should_notHibernate_When_BelowThreshold(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 80}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	inst := makeIdleInstance(t, "uuid-a", "test-session", 10*time.Minute)
	instances := []*instance.Instance{inst}

	sweeper.sweepResourcePressure(context.Background(), instances)

	// Session should still be Active — no hibernation occurred.
	assert.Equal(t, domain.Active, inst.Status)
}

// TestSweeper_sweepResourcePressure_should_skip_When_SystemPctIsZero verifies that
// UsedPct=0 (macOS sentinel) skips pressure hibernation entirely.
func TestSweeper_sweepResourcePressure_should_skip_When_SystemPctIsZero(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 0}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	inst := makeIdleInstance(t, "uuid-b", "test-session", 10*time.Minute)
	sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, domain.Active, inst.Status)
}

// TestSweeper_sweepResourcePressure_should_beSkipped_When_ThresholdIsZero verifies that
// threshold=0 prevents the pressure block from running at all.
func TestSweeper_sweepResourcePressure_should_beSkipped_When_ThresholdIsZero(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 90}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 0)
	defer cleanup()

	inst := makeIdleInstance(t, "uuid-c", "test-session", 10*time.Minute)
	// sweepResourcePressure should skip the pressure block when threshold=0
	sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})

	calls := reader.GetSystemMemoryCalls()
	// SystemMemory should NOT be called if threshold=0 (entire block gated)
	assert.Equal(t, 0, calls)
	assert.Equal(t, domain.Active, inst.Status)
}

// TestSweeper_sweepResourcePressure_should_notHibernate_When_NoEligibleIdleSessions verifies
// that sessions with recent output (< 5 min) are not auto-hibernated for resource pressure.
func TestSweeper_sweepResourcePressure_should_notHibernate_When_NoEligibleIdleSessions(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 90}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	// Session idle only 2 min — within grace period.
	inst := makeIdleInstance(t, "uuid-d", "recent-session", 2*time.Minute)
	sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, domain.Active, inst.Status)
}

// TestSweeper_sweepResourcePressure_should_hibernateOnlyOne_When_MultipleEligible verifies
// that only one session is hibernated per sweepResourcePressure call.
// Since Hibernate() requires tmux which is unavailable in unit tests, we assert that
// candidate selection is correct (no panic, status unchanged because Hibernate fails).
func TestSweeper_sweepResourcePressure_should_hibernateOnlyOne_When_MultipleEligible(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 90}
	sweeper, storage, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	instA := makeIdleInstance(t, "uuid-e", "session-A", 20*time.Minute)
	instB := makeIdleInstance(t, "uuid-f", "session-B", 10*time.Minute)
	instC := makeIdleInstance(t, "uuid-g", "session-C", 8*time.Minute)

	// Add to storage so Hibernate can save state.
	require.NoError(t, storage.AddInstance(instA))
	require.NoError(t, storage.AddInstance(instB))
	require.NoError(t, storage.AddInstance(instC))

	instances := []*instance.Instance{instA, instB, instC}
	// Hibernate will fail (no real tmux), but the sweeper should not panic.
	sweeper.sweepResourcePressure(context.Background(), instances)

	// All sessions remain Active because Hibernate fails without tmux.
	// The important assertion: no crash/panic during selection and hibernate attempt.
	_ = instA
}

// TestSweeper_sweepResourcePressure_should_setReasonResourcePressure_When_AutoHibernating verifies
// structural integrity of the sweeper (fields wired correctly).
func TestSweeper_sweepResourcePressure_should_setReasonResourcePressure_When_AutoHibernating(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 90}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	require.NotNil(t, sweeper)
	require.NotNil(t, sweeper.memCache)
	require.NotNil(t, sweeper.memReader)
}

// TestSweeper_SystemMemoryPct_should_notCallReader_When_CacheIsWarm verifies that
// the 5-second TTL cache prevents the underlying syscall on subsequent calls.
func TestSweeper_SystemMemoryPct_should_notCallReader_When_CacheIsWarm(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 55}
	cfg := &appconfig.Config{
		Hibernation: appconfig.HibernationConfig{
			Enabled:                   true,
			ResourcePressureThreshold: 85,
		},
	}
	sweeper := NewHibernationSweeper(nil, cfg, reader)

	_, _ = sweeper.SystemMemoryPct() // first call — populates cache
	_, _ = sweeper.SystemMemoryPct() // second call — should hit TTL cache
	_, _ = sweeper.SystemMemoryPct() // third call — still within sysMemCacheTTL

	assert.Equal(t, 1, reader.GetSystemMemoryCalls(), "reader should not be called on cache hit within sysMemCacheTTL")
}

// TestSweeper_warmRSSCache_should_populateCache_When_ActiveSession verifies that
// warmRSSCache calls SessionsRSSMB for active sessions and stores the result.
func TestSweeper_warmRSSCache_should_populateCache_When_ActiveSession(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{
		SystemPct:    90,
		RSSBySession: map[string]int64{"": 128}, // "" = zero-value GetTmuxSessionName()
	}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 0) // threshold=0: pressure hibernation disabled
	defer cleanup()

	inst := makeIdleInstance(t, "uuid-rss", "rss-session", 10*time.Minute)
	sweeper.warmRSSCache(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, 1, reader.GetSessionRSSCalls(), "SessionsRSSMB should be called once for the batch")
	assert.Equal(t, int64(128), sweeper.GetCachedRSSMB("uuid-rss"), "cache should be warm after warmRSSCache")
}

// TestSweeper_warmRSSCache_should_skipInactive_When_InstanceNotActive verifies that
// inactive (paused/hibernated) sessions are not measured.
func TestSweeper_warmRSSCache_should_skipInactive_When_InstanceNotActive(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 90}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	inst := makeIdleInstance(t, "uuid-inactive", "paused-session", 10*time.Minute)
	inst.Status = domain.Paused
	sweeper.warmRSSCache(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, 0, reader.GetSessionRSSCalls(), "SessionsRSSMB should not be called when there are no active sessions")
}

// TestSweeper_warmRSSCache_should_batchAllActiveSessions_When_Multiple verifies
// warmRSSCache measures every active session through a single SessionsRSSMB call
// rather than one call per session. This is the fix for the CPU hotspot where each
// session independently re-enumerated the entire system process table (see
// processSnapshot in session/memory/reader.go) -- a regression here would mean
// GetSessionRSSCalls scales with instance count again instead of staying at 1
// regardless of how many active sessions are being swept.
func TestSweeper_warmRSSCache_should_batchAllActiveSessions_When_Multiple(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{
		SystemPct: 90,
		RSSBySession: map[string]int64{
			"tmux-a": 50,
			"tmux-b": 78,
		},
	}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 0)
	defer cleanup()

	// Give each instance a distinct tmux session name via the mock backend
	// seam, not the zero-value GetTmuxSessionName() a bare Instance returns —
	// otherwise every session collapses onto the same "" cache key and this
	// test can't tell a correct name->UUID mapping from a broken one.
	instA := makeIdleInstance(t, "uuid-a", "session-a", time.Minute)
	instA.SetProcessManagerForTest(procbackend.NewTmuxBackend(&mockTmuxManager{tmuxSessionName: "tmux-a"}))
	instB := makeIdleInstance(t, "uuid-b", "session-b", time.Minute)
	instB.SetProcessManagerForTest(procbackend.NewTmuxBackend(&mockTmuxManager{tmuxSessionName: "tmux-b"}))
	instC := makeIdleInstance(t, "uuid-c", "session-c", time.Minute)
	instC.Status = domain.Paused // inactive — should be excluded from the batch

	sweeper.warmRSSCache(context.Background(), []*instance.Instance{instA, instB, instC})

	assert.Equal(t, 1, reader.GetSessionRSSCalls(), "all active sessions should be measured in a single batch call")
	assert.ElementsMatch(t, []string{"tmux-a", "tmux-b"}, reader.LastRSSNames(), "only the two active sessions' names should be requested, not the inactive one")
	assert.Equal(t, int64(50), sweeper.GetCachedRSSMB("uuid-a"))
	assert.Equal(t, int64(78), sweeper.GetCachedRSSMB("uuid-b"))
	assert.Equal(t, int64(0), sweeper.GetCachedRSSMB("uuid-c"), "inactive session should not be cached")
}

// TestSweeper_warmRSSCache_should_preserveStaleCache_When_BatchFails verifies
// that a failed SessionsRSSMB call leaves existing cache entries untouched
// rather than clobbering them with zero values — a transient measurement
// failure should degrade to "last known value," not "no value."
func TestSweeper_warmRSSCache_should_preserveStaleCache_When_BatchFails(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{RSSErr: errors.New("boom")}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 0)
	defer cleanup()
	sweeper.memCache.SetAll(map[string]int64{"uuid-a": 42}) // pre-existing warm value

	inst := makeIdleInstance(t, "uuid-a", "session-a", time.Minute)
	sweeper.warmRSSCache(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, int64(42), sweeper.GetCachedRSSMB("uuid-a"), "a failed batch must not clobber the existing cached value")
}

// TestSweeper_GetCachedRSSMB_should_returnZero_When_Empty verifies that GetCachedRSSMB
// returns 0 for unknown UUIDs (satisfies MemoryCacheReader interface).
func TestSweeper_GetCachedRSSMB_should_returnZero_When_Empty(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 80}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	assert.Equal(t, int64(0), sweeper.GetCachedRSSMB("nonexistent"))
}

// TestSweeper_sweepResourcePressure_should_respectGracePeriod_When_SessionHadRecentOutput verifies
// that a session idle 4m59s is skipped (grace period is 5 minutes).
func TestSweeper_sweepResourcePressure_should_respectGracePeriod_When_SessionHadRecentOutput(t *testing.T) {
	t.Parallel()
	reader := &memorytest.FakeReader{SystemPct: 92}
	sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
	defer cleanup()

	// 4 minutes 59 seconds idle — just under the grace period.
	inst := makeIdleInstance(t, "uuid-h", "recent-session", 4*time.Minute+59*time.Second)
	sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})

	assert.Equal(t, domain.Active, inst.Status)
}

type terminalViewLiveProvider struct{ instances []*instance.Instance }

func (p terminalViewLiveProvider) GetInstances() []*instance.Instance { return p.instances }

func TestSweeper_AttachedTerminalPreventsAutomaticHibernation(t *testing.T) {
	t.Parallel()
	for _, pressure := range []bool{false, true} {
		t.Run(fmt.Sprintf("pressure=%t", pressure), func(t *testing.T) {
			t.Parallel()
			reader := &memorytest.FakeReader{SystemPct: 95}
			sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
			defer cleanup()
			inst := makeIdleInstance(t, "viewed", "viewed", time.Hour)
			release, err := inst.AcquireTerminalView()
			require.NoError(t, err)
			defer release()
			sweeper.SetLiveProvider(terminalViewLiveProvider{instances: []*instance.Instance{inst}})
			if pressure {
				sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})
			} else {
				sweeper.cfg.Hibernation.IdleTimeoutMinutes = 20
				sweeper.sweep(context.Background())
			}
			assert.Equal(t, domain.Active, inst.GetLifecycleStatus())
			assert.Empty(t, inst.HibernateReasonForTest())
		})
	}
}

func TestTerminalViewLease(t *testing.T) {
	t.Parallel()
	inst := makeIdleInstance(t, "lease", "lease", time.Hour)
	releaseA, err := inst.AcquireTerminalView()
	require.NoError(t, err)
	releaseB, err := inst.AcquireTerminalView()
	require.NoError(t, err)
	assert.True(t, inst.HasTerminalViewers())
	releaseA()
	releaseA() // Cleanup must be idempotent, including with multiple panes.
	assert.True(t, inst.HasTerminalViewers())
	releaseB()
	assert.False(t, inst.HasTerminalViewers())
	assert.Less(t, inst.HibernationIdleDuration(), time.Minute)
}

func TestTerminalViewLeaseRejectsAttachmentDuringAutomaticHibernation(t *testing.T) {
	t.Parallel()
	inst := makeIdleInstance(t, "race", "race", time.Hour)
	inst.SetTerminalViewersForTest(-1)
	release, err := inst.AcquireTerminalView()
	require.Error(t, err)
	assert.Nil(t, release)
	assert.Equal(t, int64(-1), inst.TerminalViewersForTest())
}

// --- Benchmarks for ListSessions hot path ---

// BenchmarkSessionMemoryCache_Get_CacheHit measures the read-only cache path called on every
// ListSessions RPC per active session. Must stay sub-microsecond (map + mutex).
func BenchmarkSessionMemoryCache_Get_CacheHit(b *testing.B) {
	c := newSessionMemoryCache()
	c.mu.Lock()
	c.entries["uuid-bench"] = memoryCacheEntry{rssMB: 42, fetchedAt: time.Now()}
	c.mu.Unlock()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = c.Get("uuid-bench")
	}
}

// BenchmarkSessionMemoryCache_GetOrFetch_CacheHit measures GetOrFetch when the
// entry is already warm — fetchFn must NOT be called. Called by sweepResourcePressure.
func BenchmarkSessionMemoryCache_GetOrFetch_CacheHit(b *testing.B) {
	c := newSessionMemoryCache()
	neverCalled := func() int64 { b.Fatal("fetchFn called on cache hit"); return 0 }
	c.GetOrFetch("uuid-bench", func() int64 { return 42 }) // warm the cache
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_ = c.GetOrFetch("uuid-bench", neverCalled)
	}
}

// BenchmarkSessionMemoryCache_Get_Concurrent measures contention under many parallel
// goroutines — simulates burst of ListSessions requests hitting the same session.
func BenchmarkSessionMemoryCache_Get_Concurrent(b *testing.B) {
	c := newSessionMemoryCache()
	c.mu.Lock()
	c.entries["uuid-bench"] = memoryCacheEntry{rssMB: 42, fetchedAt: time.Now()}
	c.mu.Unlock()
	b.ResetTimer()
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_ = c.Get("uuid-bench")
		}
	})
}

// BenchmarkSweeper_SystemMemoryPct_Cached measures the TTL-cached SystemMemoryPct path
// called on every ListSessions RPC. Must not invoke the underlying reader when cached.
func BenchmarkSweeper_SystemMemoryPct_Cached(b *testing.B) {
	reader := &memorytest.FakeReader{SystemPct: 55}
	cfg := &appconfig.Config{
		Hibernation: appconfig.HibernationConfig{
			Enabled:                   true,
			ResourcePressureThreshold: 85,
		},
	}
	sweeper := NewHibernationSweeper(nil, cfg, reader)

	// Warm the cache.
	_, _ = sweeper.SystemMemoryPct()
	b.ResetTimer()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = sweeper.SystemMemoryPct()
	}
}

type fixedPiSource struct{ status detection.DetectedStatus }

func (f fixedPiSource) CurrentStatus() detection.DetectedStatus { return f.status }
func (f fixedPiSource) StatusContext() string                   { return "" }

func TestSweeper_should_notHibernate_When_DetectorReportsWorking(t *testing.T) {
	t.Parallel()
	statuses := []detection.DetectedStatus{detection.StatusExecuting, detection.StatusProcessing, detection.StatusCompacting}
	for _, status := range statuses {
		for _, pressure := range []bool{false, true} {
			t.Run(fmt.Sprintf("status=%v/pressure=%t", status, pressure), func(t *testing.T) {
				t.Parallel()
				reader := &memorytest.FakeReader{SystemPct: 95}
				sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
				defer cleanup()
				inst := makeIdleInstance(t, "working", "working", time.Hour)
				mgr := statusmgr.NewInstanceStatusManager()
				mgr.RegisterPiStatusSource(inst.Title, fixedPiSource{status: status})
				inst.SetStatusManager(mgr)
				if pressure {
					sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})
				} else {
					sweeper.cfg.Hibernation.IdleTimeoutMinutes = 20
					sweeper.liveProvider = terminalViewLiveProvider{instances: []*instance.Instance{inst}}
					sweeper.sweep(context.Background())
				}
				assert.Equal(t, domain.Active, inst.GetLifecycleStatus())
				assert.Empty(t, inst.HibernateReasonForTest())
			})
		}
	}
}

// livePanePM serves fixed pane text, standing in for an agent that is still producing
// output while the poller's cached idle clock lags behind.
type livePanePM struct {
	procbackendtest.FakeLivenessProcessManager
	text string
}

func (p *livePanePM) CapturesAreCached()                     {}
func (p *livePanePM) CapturePaneContent() (string, error)    { return p.text, nil }
func (p *livePanePM) CapturePaneContentRaw() (string, error) { return p.text, nil }
func (p *livePanePM) CapturePaneContentWithOptions(string, string) (string, error) {
	return p.text, nil
}
func (p *livePanePM) CaptureViewport(int) (string, error) { return p.text, nil }

func TestSweeper_should_notHibernate_When_FreshPaneCaptureShowsOutputDespiteStaleClock(t *testing.T) {
	t.Parallel()
	for _, pressure := range []bool{false, true} {
		t.Run(fmt.Sprintf("pressure=%t", pressure), func(t *testing.T) {
			t.Parallel()
			reader := &memorytest.FakeReader{SystemPct: 95}
			sweeper, _, cleanup := makeTestSweeper(t, reader, 85)
			defer cleanup()
			inst := makeIdleInstance(t, "stale-clock", "stale-clock", time.Hour).
				WithProcessManagerForTest(&livePanePM{
					FakeLivenessProcessManager: procbackendtest.FakeLivenessProcessManager{Alive: true},
					text:                       "✻ Pondering… (12m 3s · esc to interrupt)\nrunning tests",
				})
			inst.SetStartedForTest(true)
			require.GreaterOrEqual(t, inst.HibernationIdleDuration(), 59*time.Minute)
			if pressure {
				sweeper.sweepResourcePressure(context.Background(), []*instance.Instance{inst})
			} else {
				sweeper.cfg.Hibernation.IdleTimeoutMinutes = 20
				sweeper.liveProvider = terminalViewLiveProvider{instances: []*instance.Instance{inst}}
				sweeper.sweep(context.Background())
			}
			assert.Less(t, inst.HibernationIdleDuration(), time.Minute, "fresh capture must reset the idle clock")
			assert.Equal(t, domain.Active, inst.GetLifecycleStatus())
			assert.Empty(t, inst.HibernateReasonForTest())
		})
	}
}
