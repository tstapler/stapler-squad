// Package unfinished provides background scanning for git worktrees that have
// uncommitted changes, commits ahead of the default branch, or commits behind.
package unfinished

import (
	"context"
	"errors"
	"fmt"
	"github.com/tstapler/stapler-squad/internal/proflabel"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/linkdata/deadlock"
	"github.com/tstapler/stapler-squad/internal/dirwatch"
	"github.com/tstapler/stapler-squad/internal/qos"
	"github.com/tstapler/stapler-squad/log"
	pkgevents "github.com/tstapler/stapler-squad/pkg/events"
)

// ScanResultStatus describes the quality of a scan result.
type ScanResultStatus int

const (
	ScanResultStatusOK         ScanResultStatus = 0
	ScanResultStatusTimeout    ScanResultStatus = 1
	ScanResultStatusPermission ScanResultStatus = 2
	ScanResultStatusError      ScanResultStatus = 3
)

// defaultScanTickInterval is the backstop scan cadence; scan_skip's staleness
// bound is a multiple of it (scanSkipAgeTicks).
const defaultScanTickInterval = 5 * time.Minute

const scanQueueSize = 4096

// ScanResult holds the complete unfinished-work state for a single git worktree.
type ScanResult struct {
	RepoPath     string
	Branch       string
	WorktreePath string
	RepoName     string
	DisplayPath  string

	HasUncommitted bool
	AheadCount     int
	BehindCount    int
	DefaultBranch  string

	ChangedFiles  int
	LinesAdded    int
	LinesRemoved  int
	AheadMessages []string

	LastModified time.Time
	ScanTime     time.Time

	Status   ScanResultStatus
	ErrorMsg string

	// SessionIDs holds the UUIDs of all active stapler-squad sessions whose Path
	// matches this worktree. Multiple sessions can target the same worktree.
	SessionIDs []string
}

// IsUnfinished returns true when at least one unfinished-work criterion is met.
func (r ScanResult) IsUnfinished() bool {
	return r.HasUncommitted || r.AheadCount > 0 || r.BehindCount > 0
}

// SortByLastModified sorts a slice of ScanResult descending by LastModified.
// Equal times are broken by RepoPath+Branch for stability.
func SortByLastModified(results []ScanResult) {
	sort.Slice(results, func(i, j int) bool {
		ti, tj := results[i].LastModified, results[j].LastModified
		if ti.Equal(tj) {
			ki := results[i].RepoPath + "|" + results[i].Branch
			kj := results[j].RepoPath + "|" + results[j].Branch
			return ki < kj
		}
		return ti.After(tj)
	})
}

// WorktreeInfo is parsed from `git worktree list --porcelain`.
type WorktreeInfo struct {
	Path       string
	HEAD       string
	Branch     string
	IsBare     bool
	IsDetached bool
	IsPrunable bool
	IsLocked   bool
}

// ParseAllWorktrees parses `git worktree list --porcelain` output into WorktreeInfo slices.
// It does NOT filter—the caller decides what to skip.
func ParseAllWorktrees(output string) []WorktreeInfo {
	var results []WorktreeInfo
	var current *WorktreeInfo

	for _, line := range strings.Split(output, "\n") {
		if line == "" {
			if current != nil {
				results = append(results, *current)
				current = nil
			}
			continue
		}
		if current == nil {
			current = &WorktreeInfo{}
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			current.Path = strings.TrimPrefix(line, "worktree ")
		case strings.HasPrefix(line, "HEAD "):
			current.HEAD = strings.TrimPrefix(line, "HEAD ")
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimPrefix(line, "branch ")
			// ref is like "refs/heads/feature-auth" — strip prefix
			if strings.HasPrefix(ref, "refs/heads/") {
				current.Branch = strings.TrimPrefix(ref, "refs/heads/")
			} else {
				current.Branch = ref
			}
		case line == "bare":
			current.IsBare = true
		case line == "detached":
			current.IsDetached = true
		case strings.HasPrefix(line, "prunable"):
			current.IsPrunable = true
		case strings.HasPrefix(line, "locked"):
			current.IsLocked = true
		}
	}
	if current != nil {
		results = append(results, *current)
	}
	return results
}

// scanTask is an item to process in the worker pool.
type scanTask struct {
	repoPath string
	force    bool
}

// Scanner is the central coordinator for the unfinished-work background scan.
type Scanner struct {
	reader VCSReader
	// flags is the restart-only rollback-unit snapshot, fixed at construction.
	flags        Flags
	scanQueue    chan scanTask
	resultStore  sync.Map // map[string]ScanResult  (key = repoPath+"|"+branch)
	repoSet      sync.Map // map[string]bool (tracked repo paths, from any source)
	cacheStore   sync.Map // map[string]*worktreeCache (key = worktreePath)
	breakerStore sync.Map // map[string]*circuitBreaker (key = repoPath)

	// repoWorktrees indexes which worktreePaths belong to each repoPath, kept
	// in sync with cacheStore at every site that populates it (getOrCreateCache,
	// restoreCacheFromDisk) and pruned alongside cacheStore's own eviction in
	// persistCacheToDisk. Lets enqueueRepo's freshness check look up only the
	// handful of worktrees a given repo actually has instead of Range-scanning
	// every worktree cache entry system-wide on every enqueue — see
	// enqueueRepo's doc comment for the O(N) scan this replaces.
	repoWorktrees sync.Map // map[string]*sync.Map  (repoPath -> set[worktreePath]struct{})

	// inFlight tracks repos currently queued or being scanned (key = repoPath)
	// so a burst of triggers (fsnotify + manual Refresh + periodic tick landing
	// close together) coalesces into one scan per repo instead of queuing a
	// redundant concurrent scanRepo call for each trigger.
	inFlight sync.Map // map[string]struct{}

	eventBus   *pkgevents.EventBus
	stateStore *StateStore

	triggerCh chan struct{} // signals coordinator to run a full scan now
	// fsDebounce coalesces a burst of .git events per repo into one rescan;
	// zero (tests) handles each event immediately. fsPending holds the repos
	// with a flush timer armed, mapping repo root → widest scope seen so far
	// (guarded by fsMu so the timer's read-and-delete can't lose a widening).
	fsDebounce time.Duration
	fsMu       sync.Mutex
	fsPending  map[string]gitEventScope
	scanDoneCh chan time.Time // emits timestamp after each full scan completes
	// answered holds the tracked repos whose results have been published since
	// they were added, listFailed those whose last worktree listing failed, and
	// lastScanDone the UnixNano of the latest publish (see SnapshotCompletion).
	answered     sync.Map // map[string]struct{}
	listFailed   sync.Map // map[string]struct{}
	lastScanDone atomic.Int64

	tickInterval time.Duration // default 5 minutes, overridable in tests

	// maintenanceTickInterval paces Start's repo-cache-prune + scan-cache-persist
	// goroutine. Default 1 minute, overridable in tests via SetMaintenanceTickInterval.
	maintenanceTickInterval time.Duration

	// sessionRepos tracks repos discovered via auto-spider (session paths),
	// keyed by session UUID — not Title — so a later EventSessionDeleted
	// (which only carries SessionID, the UUID; Session is nil for delete
	// events) can look up which repo the deleted session owned (BUG-034).
	sessionRepos sync.Map // map[string]string  sessionUUID -> repoPath

	// autoSpiderEnabled controls whether SessionCreated/Updated events trigger scans.
	autoSpiderEnabled atomic.Bool

	// fsWatcher watches every tracked repo's .git dir so a real change
	// triggers an immediate targeted rescan instead of waiting for the
	// coordinator's backstop tick. nil when fsnotify is unavailable on this
	// platform — AddRepo/RemoveRepo/watchRepo are all nil-safe no-ops in that
	// case, degrading to relying solely on the (still-present) ticker.
	fsWatcher *fsnotify.Watcher

	// scanRecords holds per-repo scan state (scanstate.go): the Burst's
	// RefSnapshot while a scan runs.
	scanRecords sync.Map // map[string]*repoScanRecord (key = repoPath)
	scanStats   scanStateStats
	// clock is the injected time source for signature expiry (nil: time.Now).
	clock func() time.Time

	// shadow is the sampled legacy-path verifier (shadow_verify.go).
	shadow shadowVerifier
	// debugLog and debugOn are the debug-log seam; nil use the process logger.
	debugLog func(msg string, args ...any)
	debugOn  func() bool

	// gitwatch holds the Tier A linked-worktree watch state and test seam
	// (scanner_gitwatch.go).
	gitwatch gitwatchState

	// treeWatch reports working-tree changes (darwin FSEvents); nil when
	// unavailable, in which case the backstop tick keeps its normal period.
	// Guarded by mu; set once in Start before the coordinator launches.
	treeWatch treeWatcher
	// treeUnwatched holds repos whose working-tree watch failed (inotify
	// limit, symlink resolution): their DirtyGen stays unarmed so every scan
	// is a full walk instead of trusting caches with no tree events.
	treeUnwatched sync.Map

	// severePressureWarned rate-limits the "skipping scan under memory
	// pressure" log line to once per pressure episode rather than once per
	// skipped repo, so the warning itself can't contribute to log-driven
	// allocation pressure during a real incident.
	severePressureWarned atomic.Bool

	// cacheDirty is set whenever a worktree's cache entry changes (see
	// setCache) and cleared by persistCacheToDisk. Lets the periodic persist
	// tick skip the write entirely when nothing has changed since the last
	// one, instead of unconditionally re-marshaling and rewriting the whole
	// state file every minute forever.
	cacheDirty atomic.Bool

	// maintenanceDone is closed once the maintenance goroutine (including its
	// shutdown flush) has exited, so tests can wait before their temp dirs are
	// removed. Set by Start; nil before Start.
	maintenanceDone chan struct{}

	// wg tracks every goroutine Start launches; see Wait.
	wg sync.WaitGroup

	mu deadlock.RWMutex
}

// ScannerOption configures NewScanner and NewScannerWithReader.
type ScannerOption func(*Scanner)

// WithFlags sets the rollback-unit flags. Without it every flag is off. A
// *GoGitVCSReader that has no flags of its own adopts them.
func WithFlags(f Flags) ScannerOption { return func(s *Scanner) { s.flags = f } }

// NewScanner constructs a Scanner. Call Start(ctx) to begin background processing.
func NewScanner(eventBus *pkgevents.EventBus, stateStore *StateStore, opts ...ScannerOption) *Scanner {
	return NewScannerWithReader(eventBus, stateStore, &GoGitVCSReader{}, opts...)
}

// NewScannerWithReader constructs a Scanner with an explicit VCSReader.
// Used in tests to inject a fake or alternative implementation.
func NewScannerWithReader(eventBus *pkgevents.EventBus, stateStore *StateStore, reader VCSReader, opts ...ScannerOption) *Scanner {
	// Register the real reader for debug introspection (see currentReader's
	// doc comment) — a no-op for fake/test readers that don't match the type.
	if gg, ok := reader.(*GoGitVCSReader); ok {
		currentReader.Store(gg)
	}
	s := &Scanner{
		reader: reader,
		// One task per tracked repo fits (inFlight dedups): a dropped one stays unanswered.
		scanQueue:  make(chan scanTask, scanQueueSize),
		eventBus:   eventBus,
		stateStore: stateStore,
		triggerCh:  make(chan struct{}, 1),
		scanDoneCh: make(chan time.Time, 4),
		// fsnotify (wired in Start/AddRepo) is now the primary scan trigger —
		// this ticker is a backstop for anything fsnotify misses (e.g. a
		// worktree mtime change with no .git write), so it no longer needs
		// to run every 30s. Tests override via SetTickInterval.
		tickInterval:            defaultScanTickInterval,
		maintenanceTickInterval: 1 * time.Minute,
		fsDebounce:              fsnotifyDebounce,
	}
	for _, opt := range opts {
		opt(s)
	}
	if gg, ok := reader.(*GoGitVCSReader); ok && gg.scanSkip.flags == nil {
		gg.setFlags(s.flags)
	}
	s.autoSpiderEnabled.Store(true)
	s.gitwatch.watchWorktreeGitdirs = s.flags.WatchWorktreeGitdirs
	return s
}

// SetTickInterval overrides the default 5-minute scan tick (for tests).
func (s *Scanner) SetTickInterval(d time.Duration) {
	s.mu.Lock()
	s.tickInterval = d
	s.mu.Unlock()
}

// SetMaintenanceTickInterval overrides the default 1-minute repo-cache-prune
// and scan-cache-persist tick (for tests).
func (s *Scanner) SetMaintenanceTickInterval(d time.Duration) {
	s.mu.Lock()
	s.maintenanceTickInterval = d
	s.mu.Unlock()
}

// ScanDone returns a channel that receives the completion time of each full scan.
func (s *Scanner) ScanDone() <-chan time.Time {
	return s.scanDoneCh
}

// Start launches the coordinator goroutine, 4 worker goroutines, and (when
// available) the fsnotify watch loop that makes scanning event-driven rather
// than purely tick-driven. All goroutines exit cleanly when ctx is cancelled.
func (s *Scanner) Start(ctx context.Context) {
	s.hydrateCacheFromDisk()
	s.startTreeWatch(ctx)

	const numWorkers = 4
	for i := 0; i < numWorkers; i++ {
		s.wg.Go(func() { proflabel.Do("unfinished_scanner", func() { s.worker(ctx) }) })
	}
	s.wg.Go(func() { proflabel.Do("unfinished_scanner", func() { s.coordinator(ctx) }) })
	s.wg.Go(func() { s.subscribeToSessionEvents(ctx) })
	s.wg.Go(func() { s.pruneMissingRepos(ctx) })

	s.mu.RLock()
	injected := s.gitwatch.override != nil && !s.gitwatch.ownsOverride
	s.mu.RUnlock()
	if !injected {
		// dirwatch uses FSEvents on macOS: kqueue would hold an fd per file in
		// every linked-worktree admin dir (~5,000 fds at ~700 worktrees).
		if w, err := dirwatch.New(dirwatch.WithName("scanner-git"), dirwatch.WithRootFunc(sharedWorktreesRoot)); err != nil {
			log.Warn("fsnotify unavailable, scanner falling back to tick-only polling", "err", err)
		} else {
			s.mu.Lock()
			s.gitwatch.override = w
			s.gitwatch.resyncDelay = watchResyncDelay
			s.gitwatch.ownsOverride = true // fsnotifyLoop closes it on exit, so a restart needs a fresh one
			s.mu.Unlock()
		}
	}
	if s.activeWatcher() != nil {
		s.wg.Go(func() { s.fsnotifyLoop(ctx) })
	}

	// Runs unconditionally (not gated on reader type) so cache persistence
	// works with any VCSReader; the repo-cache pruning below only applies
	// when the reader is the real GoGitVCSReader.
	done := make(chan struct{})
	s.maintenanceDone = done
	s.wg.Go(func() {
		defer close(done)
		s.mu.RLock()
		maintenanceInterval := s.maintenanceTickInterval
		s.mu.RUnlock()
		tick := time.NewTicker(maintenanceInterval)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				s.persistCacheToDisk() // final flush so a clean shutdown doesn't lose the last <=1m of scans
				return
			case <-tick.C:
				if r, ok := s.reader.(*GoGitVCSReader); ok {
					// Proactive, budget-respecting prune: runs far more often than the
					// old 5-minute full ClearCache (every 1 minute, since a budget-based
					// prune is cheap — no full teardown, just eviction of cold/over-budget
					// entries) so cache pressure never has a chance to build up between
					// polls. Under SEVERE pressure this escalates to the old full
					// ClearCache as an emergency valve — evicting hot repos too, but only
					// when the gentler path alone isn't enough; this should be rare, and
					// firing often is itself a signal something else is wrong.
					if r.UnderSeverePressure() {
						log.Warn("severe memory pressure — clearing entire repo cache as an emergency valve")
						r.ClearCache()
					} else {
						r.PruneToMemoryBudget()
					}
					// gogitstoreRegistry's SharedObjectStores are reference-counted
					// separately from repoCache (see gogit_vcs_reader.go's
					// releaseGogitstoreRef) — a store only becomes evictable once
					// every cachedRepo that referenced it has itself been evicted
					// above, so this Prune runs every tick regardless of which
					// branch fired, mirroring the two-cache relationship rather
					// than duplicating pressure-tier logic here.
					r.gogitstoreRegistry().Prune()
				}
				s.persistCacheToDisk()
			}
		}
	})
}

// Wait blocks until every goroutine Start launched has exited, including the
// maintenance goroutine's final cache flush. Call it after cancelling Start's
// ctx; without a cancelled ctx it blocks forever.
func (s *Scanner) Wait() {
	s.wg.Wait()
}

// hydrateCacheFromDisk primes the in-memory worktreeCache from the state
// store's last persisted snapshot so a restart doesn't force recomputing
// every worktree cold. An entry is restored only within its own TTL, the
// same freshness bound a live entry is held to via worktreeCache.Get.
func (s *Scanner) hydrateCacheFromDisk() {
	if s.stateStore == nil {
		return
	}
	entries := s.stateStore.LoadScanCache()
	if len(entries) == 0 {
		return
	}

	s.mu.RLock()
	ttl := s.tickInterval
	s.mu.RUnlock()

	restored := 0
	for _, e := range entries {
		if time.Since(e.ScanTime) >= ttl {
			continue // stale — the coordinator's first tick will recompute it
		}
		c := &worktreeCache{ttl: ttl}
		c.restore(e.Result, e.ScanTime)
		s.cacheStore.Store(e.Result.WorktreePath, c)
		s.indexRepoWorktree(e.Result.RepoPath, e.Result.WorktreePath)
		restored++
	}
	if restored > 0 {
		log.Info("unfinished scanner: restored scan cache from disk", "entries", restored)
	}
}

// persistCacheToDisk snapshots every live worktree cache entry to the state
// store in one batched write, called periodically (see Start) rather than
// after every individual scanWorktree call. Two things keep this from
// becoming its own CPU/I/O hotspot as tracked worktrees accumulate over a
// long-running process:
//
//   - Entries for worktrees no longer on disk are evicted from cacheStore
//     here (nothing else does — a worktree can disappear via any cleanup
//     path, not just RemoveRepo), so the set of persisted entries can't grow
//     without bound across session churn.
//   - The write itself is skipped when cacheDirty is false, i.e. nothing
//     changed since the last persist -- an idle scanner doesn't re-marshal
//     and rewrite the whole state file every minute forever.
func (s *Scanner) persistCacheToDisk() {
	if s.stateStore == nil {
		return
	}

	// Clear the flag before reading the cache, not after: a setCache/eviction
	// that races with the Range below re-arms the flag for the *next* tick,
	// so a write landing after we've already read its (now stale) value here
	// is never permanently lost -- only deferred one cycle. Clearing after
	// Range would instead let that race silently drop the update, since the
	// flag it set could get wiped by this call's own clear.
	wasDirty := s.cacheDirty.Swap(false)

	var entries []scanCacheEntry
	var evicted int
	s.cacheStore.Range(func(k, v any) bool {
		path, _ := k.(string)
		if _, err := os.Stat(path); os.IsNotExist(err) {
			if c, ok := v.(*worktreeCache); ok {
				if result, _, hasValue := c.snapshot(); hasValue {
					s.deindexRepoWorktree(result.RepoPath, path)
				}
			}
			if r, ok := s.reader.(worktreeInvalidator); ok {
				r.ForgetWorktree(path)
			}
			s.cacheStore.Delete(k)
			evicted++
			return true
		}
		c, ok := v.(*worktreeCache)
		if !ok {
			return true
		}
		result, scanTime, hasValue := c.snapshot()
		if !hasValue {
			return true
		}
		entries = append(entries, scanCacheEntry{Result: result, ScanTime: scanTime})
		return true
	})
	if evicted > 0 {
		wasDirty = true
		log.Info("unfinished scanner: evicted scan cache entries for missing worktrees", "count", evicted)
	}

	if !wasDirty {
		return
	}
	if err := s.stateStore.SaveScanCache(entries); err != nil {
		log.Warn("unfinished scanner: failed to persist scan cache", "err", err)
		s.cacheDirty.Store(true) // retry on the next tick
	}
}

// coordinator goroutine: ticks every 30s and handles trigger signals.
func (s *Scanner) coordinator(ctx context.Context) {
	tick := time.NewTicker(s.backstopInterval())
	defer tick.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if qos.Default.Defer("unfinished_scanner", qos.BackgroundMaxDeferral) {
				continue
			}
			s.enqueueAll(false)
		case <-s.triggerCh:
			s.enqueueAll(true)
		}
	}
}

// TriggerScan signals the coordinator to run a full scan immediately.
func (s *Scanner) TriggerScan() {
	select {
	case s.triggerCh <- struct{}{}:
	default:
	}
}

// enqueueAll sends all known repos to the scan queue. force=true bypasses the
// per-worktree TTL cache — used for a user-initiated scan (button click or RPC
// call), where "nothing changed in the last 30s" is not a reason to no-op a
// request the user just explicitly made. Unanswered repos go first: they hold
// back ScanCompleted, so they must not lose their place to a full queue.
func (s *Scanner) enqueueAll(force bool) {
	var answered []string
	s.repoSet.Range(func(key, _ any) bool {
		repoPath, _ := key.(string)
		if _, ok := s.answered.Load(repoPath); ok {
			answered = append(answered, repoPath)
		} else {
			s.enqueueRepo(repoPath, force)
		}
		return true
	})
	for _, repoPath := range answered {
		s.enqueueRepo(repoPath, force)
	}
}

// EnqueueRepo queues a repo for scanning if it's not cached recently.
func (s *Scanner) EnqueueRepo(repoPath string) {
	s.enqueueRepo(repoPath, false)
}

func (s *Scanner) enqueueRepo(repoPath string, force bool) {
	// Check circuit breaker first.
	if !s.shouldScan(repoPath) {
		return
	}

	// Graceful degradation under memory pressure: skip this cycle rather than
	// pile on more allocation while the process is already under severe
	// pressure. The repo's last-known-good cached result stays in place —
	// this is a deliberate stale-over-failed trade-off, matching this
	// codebase's existing "degrade gracefully" conventions elsewhere. Rate-
	// limited to one WARN per pressure episode (not per skipped repo) so the
	// warning itself can't contribute to log-driven allocation during a real
	// incident.
	if r, ok := s.reader.(*GoGitVCSReader); ok && r.UnderSeverePressure() {
		if s.severePressureWarned.CompareAndSwap(false, true) {
			log.Warn("skipping scans under severe memory pressure — results may go stale until pressure subsides")
		}
		return
	}
	s.severePressureWarned.Store(false)

	// Check worktree-level TTL cache: if any worktree for this repo is fresh,
	// skip. Looks up repoWorktrees' per-repo index (populated by
	// indexRepoWorktree at every cacheStore write site) instead of Range-
	// scanning every worktree cache entry system-wide — enqueueAll calls this
	// once per tracked repo, so the old approach cost O(repos × total cached
	// worktrees) per tick; this is O(worktrees for this one repo).
	recent := false
	if v, ok := s.repoWorktrees.Load(repoPath); ok {
		if set, ok := v.(*sync.Map); ok {
			set.Range(func(k, _ any) bool {
				worktreePath, _ := k.(string)
				if cv, ok := s.cacheStore.Load(worktreePath); ok {
					if c, ok := cv.(*worktreeCache); ok {
						if _, fresh := c.Get(); fresh {
							recent = true
							return false // stop iteration
						}
					}
				}
				return true
			})
		}
	}
	// An unanswered repo is scanned even when fresh: a cache restored at startup is unpublished.
	_, answered := s.answered.Load(repoPath)
	if recent && !force && answered && !s.siblingSignatureChanged(repoPath) {
		return
	}

	// Coalesce: if this repo is already queued or being scanned, don't stack
	// another task behind it — the in-flight scan will already pick up
	// current state by the time it runs.
	if _, alreadyQueued := s.inFlight.LoadOrStore(repoPath, struct{}{}); alreadyQueued {
		return
	}

	select {
	case s.scanQueue <- scanTask{repoPath: repoPath, force: force}:
	default:
		s.inFlight.Delete(repoPath)
		log.Warn("scan queue full, dropping repo", "repo", repoPath)
	}
}

// worker goroutine: consumes tasks from scanQueue.
func (s *Scanner) worker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case task, ok := <-s.scanQueue:
			if !ok {
				return
			}
			started := s.now()
			results := s.scanRepo(ctx, task.repoPath, task.force)
			if ctx.Err() == nil { // a cancelled scan has not answered for the repo
				s.publishResults(task.repoPath, results)
			}
			recordScanCycle()
			recordScanCycleDuration(s.now().Sub(started))
			s.inFlight.Delete(task.repoPath)
		}
	}
}

// scanRepo enumerates all worktrees in the given repo root and scans each one.
func (s *Scanner) scanRepo(ctx context.Context, repoPath string, force bool) []ScanResult {
	worktrees, err := s.reader.ListWorktrees(repoPath)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			s.recordTimeout(repoPath)
			log.Warn("worktree list timed out", "repo", repoPath)
		} else {
			log.Debug("worktree list error", "repo", repoPath, "err", err)
		}
		s.listFailed.Store(repoPath, struct{}{})
		return nil
	}
	s.clearListFailure(repoPath)
	if len(worktrees) == 0 {
		return nil
	}

	// Resolve default branch once per repo.
	defaultBranch := s.reader.ResolveDefaultBranch(repoPath)

	// The Burst's RefSnapshot lives exactly as long as this call.
	s.beginBurst(repoPath, defaultBranch, worktreePaths(worktrees))
	defer s.endBurst(repoPath)
	defer s.logScanCycle(repoPath, len(worktrees))()

	var results []ScanResult
	for _, wt := range s.changedFirst(repoPath, worktrees) {
		if wt.IsBare || wt.IsDetached || wt.IsPrunable {
			continue
		}
		if wt.Branch == "" {
			continue
		}
		result := s.scanWorktree(ctx, wt, defaultBranch, repoPath, force)
		if ctx.Err() != nil {
			return nil // shutting down: the partial scan is neither published nor cached
		}
		if result.Status == ScanResultStatusOK && !result.IsUnfinished() {
			// Worktree went clean (e.g. the only uncommitted file was deleted) —
			// remove any stale entry left in resultStore. Mirrors the CleanWorktree
			// removal pattern in review_queue_poller.go, which drops a stale
			// UncommittedChanges queue entry once the determiner reports the
			// worktree clean.
			s.removeStaleResult(repoPath, wt.Branch)
			continue // clean worktree — skip
		}
		results = append(results, result)
	}

	s.resetBreaker(repoPath)
	return results
}

// scanWorktree produces a ScanResult for a single git worktree.
func (s *Scanner) scanWorktree(ctx context.Context, wt WorktreeInfo, defaultBranch, repoPath string, force bool) ScanResult {
	result := ScanResult{
		RepoPath:      repoPath,
		Branch:        wt.Branch,
		WorktreePath:  wt.Path,
		RepoName:      filepath.Base(repoPath),
		DefaultBranch: defaultBranch,
		ScanTime:      time.Now(),
	}

	// Display path with ~ substitution.
	if home, err := os.UserHomeDir(); err == nil {
		if strings.HasPrefix(wt.Path, home) {
			result.DisplayPath = "~" + wt.Path[len(home):]
		} else {
			result.DisplayPath = wt.Path
		}
	} else {
		result.DisplayPath = wt.Path
	}

	// Last modified: mtime of the worktree dir.
	if fi, err := os.Stat(wt.Path); err == nil {
		result.LastModified = fi.ModTime()
	}

	// Check cache — skipped when force is set, so a user-initiated scan (Refresh
	// button, ScanUnfinishedWork RPC) always re-reads live git state instead of
	// returning up-to-30s-stale data.
	cache := s.getOrCreateCache(wt.Path)
	s.indexRepoWorktree(repoPath, wt.Path)
	if !force {
		if cached, ok := cache.Get(); ok {
			return cached
		}
	}

	shadow := s.beginShadow(repoPath, wt.Path)
	defer shadow.release()

	uncommitted, pass, err := s.hasUncommitted(wt.Path)
	if err != nil {
		if strings.Contains(err.Error(), "timed out") {
			result.Status = ScanResultStatusTimeout
			result.ErrorMsg = fmt.Sprintf("HasUncommitted timed out for %s", wt.Path)
			s.recordTimeout(repoPath)
			s.setCache(cache, result)
			return result
		}
		result.Status = ScanResultStatusError
		result.ErrorMsg = err.Error()
		s.setCache(cache, result)
		return result
	}
	result.HasUncommitted = uncommitted

	if defaultBranch != "" {
		s.fillCommittedState(ctx, &result, repoPath, wt.Path, defaultBranch)
		if ctx.Err() != nil {
			return result // cancelled mid-walk: zero counts must not reach the cache
		}
	}

	// Skip when uncommitted is false: DiffShortstat re-derives the identical
	// staged/unstaged/untracked classification HasUncommitted just computed
	// (same index, same HEAD tree, same disk stat pass) purely to report a
	// stat that's necessarily {0,0,0} for a clean worktree. Benchmarked at
	// ~1.7-2x the allocations and ~20-67% more wall time versus HasUncommitted
	// alone (BenchmarkScanWorktree_DuplicateClassificationWork,
	// gogit_vcs_reader_shellout_bench_test.go) — pure waste on the common case
	// of an idle, already-clean worktree in a large fleet.
	if uncommitted {
		if d, dErr := s.diffShortstat(wt.Path, pass); dErr == nil {
			result.ChangedFiles = d.Files
			result.LinesAdded = d.Insertions
			result.LinesRemoved = d.Deletions
		}
	}

	result.Status = ScanResultStatusOK
	shadow.finish(&result, defaultBranch)
	s.setCache(cache, result)
	return result
}

// setCache stores result in cache and marks the persisted scan cache dirty,
// so the next periodic persistCacheToDisk tick knows there's something new
// to write instead of redundantly rewriting an unchanged state file.
func (s *Scanner) setCache(cache *worktreeCache, result ScanResult) {
	cache.Set(result)
	s.cacheDirty.Store(true)
}

// parseDiffShortstat parses "3 files changed, 142 insertions(+), 28 deletions(-)" into a DiffStat.
func parseDiffShortstat(s string) DiffStat {
	var d DiffStat
	if s == "" {
		return d
	}
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		fields := strings.Fields(part)
		if len(fields) < 2 {
			continue
		}
		n, err := strconv.Atoi(fields[0])
		if err != nil {
			continue
		}
		kw := strings.ToLower(fields[1])
		switch {
		case strings.HasPrefix(kw, "file"):
			d.Files = n
		case strings.HasPrefix(kw, "insertion"):
			d.Insertions = n
		case strings.HasPrefix(kw, "deletion"):
			d.Deletions = n
		}
	}
	return d
}

// publishResults emits UnfinishedWorkUpdated events for repoPath's changed scan results.
func (s *Scanner) publishResults(repoPath string, results []ScanResult) {
	for _, result := range results {
		key := result.RepoPath + "|" + result.Branch

		// Check dismiss/snooze state.
		if s.stateStore != nil {
			if s.stateStore.IsDismissed(result.RepoPath, result.Branch) {
				continue
			}
			if s.stateStore.IsSnoozed(result.RepoPath, result.Branch, result.WorktreePath) {
				continue
			}
		}

		// Only emit if changed from stored state.
		prevRaw, loaded := s.resultStore.Load(key)
		changed := !loaded
		if !changed {
			prev, _ := prevRaw.(ScanResult)
			// Simple change detection: compare key fields.
			changed = prev.HasUncommitted != result.HasUncommitted ||
				prev.AheadCount != result.AheadCount ||
				prev.BehindCount != result.BehindCount ||
				prev.Status != result.Status
		}

		s.resultStore.Store(key, result)

		if changed && s.eventBus != nil {
			evt := newUnfinishedWorkUpdatedEvent(result)
			s.eventBus.Publish(evt)
		}
	}

	s.markAnswered(repoPath) // only now that the results are stored, so a final snapshot includes them

	// After scan batch, emit ScanCompleted.
	if s.eventBus != nil {
		s.eventBus.Publish(newScanCompletedEvent())
	}
	select {
	case s.scanDoneCh <- time.Now():
	default:
	}
}

// ResolveDefaultBranch delegates to the underlying VCSReader.
func (s *Scanner) ResolveDefaultBranch(repoPath string) string {
	return s.reader.ResolveDefaultBranch(repoPath)
}

// GetAllResults returns a snapshot of all stored scan results (excluding dismissed/snoozed).
func (s *Scanner) GetAllResults() []ScanResult {
	var results []ScanResult
	s.resultStore.Range(func(_, v any) bool {
		r, _ := v.(ScanResult)
		if s.stateStore != nil {
			if s.stateStore.IsDismissed(r.RepoPath, r.Branch) {
				return true
			}
			if s.stateStore.IsSnoozed(r.RepoPath, r.Branch, r.WorktreePath) {
				return true
			}
		}
		results = append(results, r)
		return true
	})
	SortByLastModified(results)
	return results
}

// GetResultByKey returns a single stored result by (repoPath, branch).
func (s *Scanner) GetResultByKey(repoPath, branch string) (ScanResult, bool) {
	key := repoPath + "|" + branch
	v, ok := s.resultStore.Load(key)
	if !ok {
		return ScanResult{}, false
	}
	r, _ := v.(ScanResult)
	return r, true
}

// RemoveResult removes a result from the store (called after dismiss/snooze).
func (s *Scanner) RemoveResult(repoPath, branch string) {
	key := repoPath + "|" + branch
	s.resultStore.Delete(key)
}

// removeStaleResult removes a previously stored result for a worktree that is
// now clean and publishes EventUnfinishedWorkRemoved so subscribers drop it
// immediately, rather than waiting for it to silently age out. No-op (and no
// event) if nothing was stored for this key.
func (s *Scanner) removeStaleResult(repoPath, branch string) {
	key := repoPath + "|" + branch
	if _, loaded := s.resultStore.LoadAndDelete(key); loaded && s.eventBus != nil {
		s.eventBus.Publish(&pkgevents.Event{
			Type:      EventUnfinishedWorkRemoved,
			Timestamp: time.Now(),
			Context:   key,
		})
	}
}

// AddRepo adds a repo path to the scan set, registers it with the fsnotify
// watcher (the sole choke point every repo-discovery path — pinned, watch-dir
// walk, or session auto-spider — funnels through, so every tracked repo gets
// event-driven scanning regardless of how it was discovered), and immediately
// enqueues it for an initial scan.
func (s *Scanner) AddRepo(repoPath string) {
	if _, tracked := s.repoSet.Load(repoPath); !tracked {
		s.answered.Delete(repoPath) // a publish racing RemoveRepo can leave a mark behind
	}
	s.repoSet.Store(repoPath, true)
	s.watchRepo(repoPath)
	s.EnqueueRepo(repoPath)
	s.scheduleWatchResync(repoPath)
}

// scheduleWatchResync re-enqueues repoPath once, watchResyncDelay after its
// watch was registered: an FSEvents stream can deliver its first event seconds
// late, or lose one right after starting, with no error, so one late rescan
// closes that window. Zero delay (kqueue, tests) disables it.
func (s *Scanner) scheduleWatchResync(repoPath string) {
	s.mu.RLock()
	d := s.gitwatch.resyncDelay
	s.mu.RUnlock()
	if d <= 0 {
		return
	}
	time.AfterFunc(d, func() {
		if _, tracked := s.repoSet.Load(repoPath); tracked {
			s.EnqueueRepo(repoPath)
		}
	})
}

// IsTracked reports whether repoPath is currently in the scan set, regardless
// of which source (pinned, watch-dir, session auto-spider) added it.
func (s *Scanner) IsTracked(repoPath string) bool {
	_, tracked := s.repoSet.Load(repoPath)
	return tracked
}

// RemoveRepo removes a repo from the scan set, purges its results, and
// unregisters its fsnotify watch.
func (s *Scanner) RemoveRepo(repoPath string) {
	s.repoSet.Delete(repoPath)
	s.unwatchRepo(repoPath)
	s.forgetRepoWorktrees(repoPath)
	// Purge cached results for this repo.
	s.resultStore.Range(func(k, _ any) bool {
		key, _ := k.(string)
		if strings.HasPrefix(key, repoPath+"|") {
			s.resultStore.Delete(k)
		}
		return true
	})
	// repoWorktrees has no other eviction path for a repo that's fully
	// removed (not just missing one worktree) — without this, every repo
	// ever tracked leaves an empty *sync.Map behind for the process lifetime.
	s.repoWorktrees.Delete(repoPath)
	s.scanRecords.Delete(repoPath)
	s.answered.Delete(repoPath)
	s.listFailed.Delete(repoPath)
	// This may have been the last repo watchers were waiting on.
	if s.eventBus != nil {
		s.eventBus.Publish(newScanCompletedEvent())
	}
}

// forgetRepoWorktrees drops the reader's cached state, including reachable
// sets, for repoPath and its worktrees. Must run before repoWorktrees is cleared.
func (s *Scanner) forgetRepoWorktrees(repoPath string) {
	r, ok := s.reader.(worktreeInvalidator)
	if !ok {
		return
	}
	r.ForgetWorktree(repoPath)
	if v, ok := s.repoWorktrees.Load(repoPath); ok {
		if set, ok := v.(*sync.Map); ok {
			set.Range(func(k, _ any) bool {
				if wt, _ := k.(string); wt != "" {
					r.ForgetWorktree(wt)
				}
				return true
			})
		}
	}
}

// pruneRepoInterval is a var (not a const) so tests can shrink it instead of
// waiting out the real 5-minute cadence.
var pruneRepoInterval = 5 * time.Minute

// pruneMissingRepos is a backstop, independent of the explicit RemoveRepo
// call sites (BacklogService.cleanupItemWorktreesExcept,
// subscribeToSessionEvents's EventSessionDeleted handling): periodically
// checks every currently-registered repo path still exists on disk and
// removes any that don't. Catches any worktree/repo removal path — present
// or future — that doesn't explicitly call RemoveRepo, so this class of bug
// (BUG-034: a repo watched forever after the session/worktree that owned it
// is long gone) can't silently reappear the next time a new cleanup path is
// added without remembering to wire this in. Cheap: one os.Stat per
// registered repo, once per tick, no scan/allocation work.
func (s *Scanner) pruneMissingRepos(ctx context.Context) {
	tick := time.NewTicker(pruneRepoInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			var stale []string
			s.repoSet.Range(func(key, _ any) bool {
				repoPath, _ := key.(string)
				if repoPath == "" {
					return true
				}
				if _, err := os.Stat(repoPath); os.IsNotExist(err) {
					stale = append(stale, repoPath)
				}
				return true
			})
			for _, repoPath := range stale {
				log.Info("pruning repo removed from disk", "path", repoPath)
				s.RemoveRepo(repoPath)
			}
		}
	}
}

// AddPinnedRepo validates that path is a git repo, then adds it.
func (s *Scanner) AddPinnedRepo(repoPath string) error {
	if _, err := os.Stat(repoPath); err != nil {
		return fmt.Errorf("path does not exist: %w", err)
	}
	gitDir := filepath.Join(repoPath, ".git")
	if _, err := os.Stat(gitDir); err != nil {
		return fmt.Errorf("path is not a git repository (no .git dir): %s", repoPath)
	}
	s.AddRepo(repoPath)
	return nil
}

// RemovePinnedRepo removes a pinned repo from scanning.
func (s *Scanner) RemovePinnedRepo(repoPath string) {
	s.RemoveRepo(repoPath)
}

// SetAutoSpider enables or disables auto-spider of session paths.
func (s *Scanner) SetAutoSpider(enabled bool) {
	s.autoSpiderEnabled.Store(enabled)
}

// subscribeToSessionEvents listens for SessionCreated/Updated events and
// auto-spiders their repo into the scan set, and for SessionDeleted events to
// remove it again (BUG-034) — without this half of the symmetry, every
// auto-spidered repo stayed watched forever, even long after its session
// (and the worktree it pointed at) was gone. A repo is only actually removed
// once no other tracked session still references it (sessionRepos is checked
// for any other entry pointing at the same repoRoot first), so two sessions
// sharing one repo root (e.g. two non-worktree sessions in the same project)
// don't have their scanning cut out from under the surviving one.
func (s *Scanner) subscribeToSessionEvents(ctx context.Context) {
	if s.eventBus == nil {
		return
	}
	ch, id := s.eventBus.Subscribe(ctx)
	defer s.eventBus.Unsubscribe(id)

	for {
		select {
		case <-ctx.Done():
			return
		case evt, ok := <-ch:
			if !ok {
				return
			}
			switch evt.Type {
			case pkgevents.EventSessionCreated, pkgevents.EventSessionUpdated:
				if !s.autoSpiderEnabled.Load() {
					continue
				}
				if evt.Session == nil {
					continue
				}
				snap := evt.Session.Snapshot()
				if snap.Path == "" {
					continue
				}
				repoRoot := findGitRepoRootSimple(snap.Path)
				if repoRoot == "" {
					continue
				}
				s.sessionRepos.Store(snap.UUID, repoRoot)
				s.AddRepo(repoRoot)
			case pkgevents.EventSessionDeleted:
				s.forgetSessionRepo(evt.SessionID)
			}
		}
	}
}

// forgetSessionRepo drops sessionUUID's entry from sessionRepos and, if no
// other tracked session still references the same repo root, tells the
// scanner to stop watching it (BUG-034). No-op if sessionUUID was never
// auto-spidered (e.g. a pinned repo, or auto-spider was disabled).
func (s *Scanner) forgetSessionRepo(sessionUUID string) {
	if sessionUUID == "" {
		return
	}
	v, loaded := s.sessionRepos.LoadAndDelete(sessionUUID)
	if !loaded {
		return
	}
	repoRoot, _ := v.(string)
	if repoRoot == "" {
		return
	}
	stillReferenced := false
	s.sessionRepos.Range(func(_, other any) bool {
		if otherRepo, _ := other.(string); otherRepo == repoRoot {
			stillReferenced = true
			return false
		}
		return true
	})
	if !stillReferenced {
		s.RemoveRepo(repoRoot)
	}
}

// findGitRepoRootSimple walks up from path to find the first directory containing .git.
func findGitRepoRootSimple(path string) string {
	cur := path
	for {
		gitDir := filepath.Join(cur, ".git")
		if _, err := os.Stat(gitDir); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// getOrCreateCache returns the worktreeCache for a given path, creating if
// absent. TTL tracks s.tickInterval rather than a fixed duration: fsnotify
// already invalidates an entry the moment a real .git change lands (see
// fsnotifyLoop), so a shorter TTL only forces the backstop tick to redo a
// full HasUncommitted() walk on every worktree, every tick, for nothing.
func (s *Scanner) getOrCreateCache(worktreePath string) *worktreeCache {
	s.mu.RLock()
	ttl := s.tickInterval
	s.mu.RUnlock()
	v, _ := s.cacheStore.LoadOrStore(worktreePath, &worktreeCache{ttl: ttl})
	c, _ := v.(*worktreeCache)
	return c
}

// worktreeInvalidator is implemented by VCSReaders that keep their own
// TTL-cached results (GoGitVCSReader), so a change event can evict them.
type worktreeInvalidator interface {
	InvalidateWorktree(worktreePath string)
	ForgetWorktree(worktreePath string)
}

// InvalidateCache invalidates the scan cache and the reader's cached git
// results for a given worktree path, so the rescan it triggers re-populates
// them from the changed repo rather than serving a pre-change value.
func (s *Scanner) InvalidateCache(worktreePath string) {
	if v, ok := s.cacheStore.Load(worktreePath); ok {
		if c, ok := v.(*worktreeCache); ok {
			c.Invalidate()
		}
	}
	if r, ok := s.reader.(worktreeInvalidator); ok {
		r.InvalidateWorktree(worktreePath)
	}
}

// invalidateRepo is InvalidateCache for repoPath and every linked worktree of
// it: a write under the repo's .git dir (refs, packed objects) can change any
// of them.
func (s *Scanner) invalidateRepo(repoPath string) {
	s.InvalidateCache(repoPath)
	if v, ok := s.repoWorktrees.Load(repoPath); ok {
		if set, ok := v.(*sync.Map); ok {
			set.Range(func(k, _ any) bool {
				if wt, _ := k.(string); wt != "" {
					s.InvalidateCache(wt)
				}
				return true
			})
		}
	}
}

// indexRepoWorktree records that worktreePath belongs to repoPath in
// repoWorktrees, so enqueueRepo can look up exactly this repo's worktrees
// instead of scanning every cache entry system-wide. Safe to call
// redundantly — LoadOrStore/Store are idempotent for an already-indexed pair.
func (s *Scanner) indexRepoWorktree(repoPath, worktreePath string) {
	if repoPath == "" || worktreePath == "" {
		return
	}
	v, _ := s.repoWorktrees.LoadOrStore(repoPath, &sync.Map{})
	set, _ := v.(*sync.Map)
	if set != nil {
		set.Store(worktreePath, struct{}{})
	}
}

// deindexRepoWorktree removes worktreePath from repoPath's entry in
// repoWorktrees. Called alongside cacheStore's own eviction (see
// persistCacheToDisk) so the index doesn't grow unbounded across worktrees
// that no longer exist on disk.
func (s *Scanner) deindexRepoWorktree(repoPath, worktreePath string) {
	if repoPath == "" {
		return
	}
	if v, ok := s.repoWorktrees.Load(repoPath); ok {
		if set, ok := v.(*sync.Map); ok {
			set.Delete(worktreePath)
		}
	}
}

// --- Circuit breaker ---

type circuitBreaker struct {
	mu                  deadlock.Mutex
	consecutiveTimeouts int
	backoffUntil        time.Time
}

func (s *Scanner) getBreakerFor(repoPath string) *circuitBreaker {
	v, _ := s.breakerStore.LoadOrStore(repoPath, &circuitBreaker{})
	b, _ := v.(*circuitBreaker)
	return b
}

func (s *Scanner) shouldScan(repoPath string) bool {
	b := s.getBreakerFor(repoPath)
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.backoffUntil.IsZero() && time.Now().Before(b.backoffUntil) {
		return false
	}
	return true
}

func (s *Scanner) recordTimeout(repoPath string) {
	b := s.getBreakerFor(repoPath)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.consecutiveTimeouts++
	if b.consecutiveTimeouts >= 3 {
		b.backoffUntil = time.Now().Add(5 * time.Minute)
		log.Warn("circuit breaker triggered, backing off", "repo", repoPath, "backoff", "5m")
	}
}

func (s *Scanner) resetBreaker(repoPath string) {
	b := s.getBreakerFor(repoPath)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.consecutiveTimeouts = 0
	b.backoffUntil = time.Time{}
}
