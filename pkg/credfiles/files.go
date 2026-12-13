package credfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Files is the set of regular files below some directories. A hard link has no name that
// points back, so the only way to tell one is to compare file identities. The directories
// are read in the background as soon as the set is made, within a time and entry budget.
//
// Until they have been read, or when the budget ran out, a file that has several names (and
// lives on a device the directories live on) counts as one of them: the answer fails
// closed for exactly the files that could be links. Once they have been read the answer is
// exact and does not depend on the link count, so a link made or removed while a file is
// being opened cannot hide it.
type Files struct {
	maxEntries int
	maxTime    time.Duration
	devices    []uint64 // of the directories; a hard link lives on one of them

	// sets has one entry per directory, in the order they are read (the credential
	// directories first, as listed in Paths). A set is published when its directory has been
	// read, and then only read.
	sets []*rootSet
	done chan struct{}
	// complete and finishedAt are written before done is closed and only read after.
	complete   bool
	finishedAt time.Time
	// waited is set by the first WaitOnce, so only one request pays the wait.
	waited atomic.Bool
}

type rootSet struct {
	path string
	info os.FileInfo // the directory as it was when the set was made
	ids  idSet
	done atomic.Bool
}

// Options bound and steer a walk. The zero value is the production setting.
type Options struct {
	MaxEntries int
	MaxTime    time.Duration
	// Gate, when set, holds the walk back until it is closed (tests).
	Gate <-chan struct{}
	// Seed is a previous complete result: the directories it has read are not read again
	// (until the next refresh), so only a directory that is new since is unknown.
	Seed *Files
}

const (
	// walkEntries and walkTime bound one walk: well above a large browser profile, far
	// below anything that would hold a process hostage.
	walkEntries = 3_000_000
	walkTime    = 45 * time.Second
	// filesTTL is how often a finished walk is refreshed; a refresh never hides what the
	// finished one knew. After a walk that ran out of budget the next one waits longer,
	// doubling up to maxBackoff.
	filesTTL   = time.Minute
	minBackoff = 2 * time.Minute
	maxBackoff = 10 * time.Minute
	// defaultWait is how long a request waits for a walk that is still running.
	defaultWait = 150 * time.Millisecond
	// seedMaxAge is how old a finished walk may be and still stand in for directories that
	// have not changed identity; older than that, they are read again.
	seedMaxAge = 10 * time.Minute
)

// stateSkip are the directories of the state directory that hold user content (session
// worktrees, attachments) rather than application state.
func stateSkip() []string { return []string{"worktrees", "attachments", "uploads"} }

// startFiles makes a set and starts reading its directories.
func startFiles(roots, state []string, o Options) *Files {
	f := &Files{maxEntries: o.MaxEntries, maxTime: o.MaxTime, done: make(chan struct{})}
	if f.maxEntries == 0 {
		f.maxEntries = walkEntries
	}
	if f.maxTime == 0 {
		f.maxTime = walkTime
	}
	for _, d := range slices.Concat(roots, state) {
		if fi, err := os.Stat(d); err == nil {
			if dev, ok := deviceOf(fi); ok && !slices.Contains(f.devices, dev) {
				f.devices = append(f.devices, dev)
			}
		}
	}
	for _, d := range slices.Concat(roots, state) {
		info, _ := os.Stat(d)
		if known := o.Seed.setFor(d, info); known != nil {
			f.sets = append(f.sets, known)
		} else {
			f.sets = append(f.sets, &rootSet{path: d, info: info})
		}
	}
	l := joinable()
	go func() {
		defer l.wg.Done()
		if o.Gate != nil {
			select {
			case <-o.Gate:
			case <-l.stop:
			}
		}
		f.walkAll(len(roots), l.stop)
	}()
	return f
}

// life groups the walks started since the last StopAll so that it can end and join them.
type life struct {
	stop chan struct{}
	wg   sync.WaitGroup
}

var (
	lifeMu  sync.Mutex                         //nolint:gochecknoglobals // guards current
	current = &life{stop: make(chan struct{})} //nolint:gochecknoglobals // see StopAll
)

// joinable registers one more goroutine with the current life; the caller calls Done.
func joinable() *life {
	lifeMu.Lock()
	defer lifeMu.Unlock()
	current.wg.Add(1)
	return current
}

// StopAll ends every walk in flight (their results are marked incomplete, so they refuse
// rather than allow), waits for their goroutines, and forgets the cached walks. The package
// stays usable: a later NewFiles starts afresh. Call it when the process component that
// asked for the walks shuts down.
func StopAll() {
	lifeMu.Lock()
	old := current
	current = &life{stop: make(chan struct{})}
	lifeMu.Unlock()
	filesMu.Lock()
	clear(filesCache)
	filesMu.Unlock()
	close(old.stop)
	old.wg.Wait()
}

type cachedFiles struct {
	cur        *Files
	sig        []os.FileInfo // identity of the directories
	startedAt  time.Time
	refreshing bool
	backoff    time.Duration
	roots      []string
	state      []string
	opts       Options
}

var (
	filesMu    sync.Mutex                  //nolint:gochecknoglobals // process-wide cache of directory walks
	filesCache = map[string]*cachedFiles{} //nolint:gochecknoglobals // guarded by filesMu
)

// NewFiles describes the files below roots, and the application files of the state
// directories (not their session worktrees and attachments). The result is shared between
// callers asking for the same directories, and the directories start being read at once.
// It stays valid while the directories keep their identity; a finished walk is refreshed in
// the background (every filesTTL, less often after one that ran out of budget) and the
// refresh replaces it only when it is done, so nothing is ever hidden while it runs. A file
// created deeper in a directory, and hard linked, between refreshes is not known.
func NewFiles(roots []string, state ...string) *Files {
	return cachedFor(roots, state, Options{})
}

func cacheKey(roots, state []string) string {
	return strings.Join(roots, "\x00") + "\x01" + strings.Join(state, "\x00")
}

func identities(roots, state []string) []os.FileInfo {
	var sig []os.FileInfo
	for _, d := range slices.Concat(roots, state) {
		if fi, err := os.Stat(d); err == nil {
			sig = append(sig, fi)
		}
	}
	return sig
}

func sameIdentity(a, b []os.FileInfo) bool {
	return slices.EqualFunc(a, b, os.SameFile)
}

func cachedFor(roots, state []string, o Options) *Files {
	key, sig := cacheKey(roots, state), identities(roots, state)
	filesMu.Lock()
	defer filesMu.Unlock()
	if c := filesCache[key]; c != nil && sameIdentity(c.sig, sig) {
		if !c.refreshing && time.Since(c.startedAt) >= c.interval() && c.finished() {
			c.refreshing = true
			l := joinable()
			go func() {
				defer l.wg.Done()
				c.refresh()
			}()
		}
		return c.cur
	}
	for k, old := range filesCache {
		if time.Since(old.startedAt) > 10*maxBackoff {
			delete(filesCache, k)
		}
	}
	fresh := o // a refresh reads everything again: it is not seeded
	o.Seed = seedFor(roots, state)
	c := &cachedFiles{
		cur: startFiles(roots, state, o), sig: sig, startedAt: time.Now(),
		roots: slices.Clone(roots), state: slices.Clone(state), opts: fresh,
	}
	filesCache[key] = c
	return c.cur
}

// seedFor finds a complete walk of some of the same directories (an earlier one of these, or
// of fewer when a credential directory has been made since), to answer from while the new
// one runs. Its answers are about directories that have kept their path; a deleted file whose
// number is reused can only add a refusal.
func seedFor(roots, state []string) *Files {
	want := slices.Concat(roots, state)
	var best *Files
	for _, c := range filesCache {
		if !c.finished() || !c.cur.complete {
			continue
		}
		if !slices.ContainsFunc(c.cur.sets, func(rs *rootSet) bool { return !slices.Contains(want, rs.path) }) &&
			(best == nil || len(c.cur.sets) > len(best.sets)) {
			best = c.cur
		}
	}
	return best
}

func (c *cachedFiles) finished() bool {
	select {
	case <-c.cur.done:
		return true
	default:
		return false
	}
}

// interval is how long the current walk is kept before the next one starts.
func (c *cachedFiles) interval() time.Duration {
	if c.finished() && !c.cur.complete {
		return max(c.backoff, minBackoff)
	}
	return filesTTL
}

// refresh reads the directories again and swaps the result in once it is done. A refresh
// that ran out of budget does not replace a complete result.
func (c *cachedFiles) refresh() {
	next := startFiles(c.roots, c.state, c.opts)
	<-next.done
	filesMu.Lock()
	defer filesMu.Unlock()
	if next.complete || !c.cur.complete {
		c.cur = next
	}
	if next.complete {
		c.backoff = 0
	} else {
		c.backoff = min(max(2*c.backoff, minBackoff), maxBackoff)
	}
	c.startedAt = time.Now()
	c.refreshing = false
}

// Ready waits at most wait for the walk to finish and reports whether it finished within
// its budget, so that every answer is exact.
func (f *Files) Ready(wait time.Duration) bool {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-f.done:
		return f.complete
	case <-timer.C:
		return false
	}
}

// StartFiles is NewFiles without the shared cache and with explicit options.
func StartFiles(roots, state []string, o Options) *Files { return startFiles(roots, state, o) }

// WaitOnce is Ready for the first caller only: the first request that finds the walk unknown
// gives it a bounded moment, later ones go straight on (the link-count rule applies to them),
// so a slow walk costs one request the wait, not every request.
func (f *Files) WaitOnce(wait time.Duration) bool {
	select {
	case <-f.done:
		return f.complete
	default:
	}
	if f.waited.Swap(true) {
		return false
	}
	return f.Ready(wait)
}

// Has is HasWithin with the default wait.
func (f *Files) Has(info os.FileInfo) bool { return f.HasWithin(info, defaultWait) }

// Contains reports whether info is one of the files, and whether that is known: false,
// false while the directories are being read or when the walk ran out of budget.
func (f *Files) Contains(info os.FileInfo) (found, known bool) {
	if f == nil {
		return false, true
	}
	// A directory that has been read answers for itself, even when the walk as a whole
	// has not finished or ran out of budget: a hit is exact.
	if f.hit(info) {
		return true, true
	}
	select {
	case <-f.done:
		if f.complete {
			return false, true
		}
	default:
	}
	return false, false
}

// hit reports whether info is a file of a directory that has been read.
func (f *Files) hit(info os.FileInfo) bool {
	return slices.ContainsFunc(f.sets, func(rs *rootSet) bool { return rs.done.Load() && rs.ids.has(info) })
}

// setFor returns the finished set of a directory, if this walk has read that very directory
// (not another one made at the same path).
func (f *Files) setFor(path string, info os.FileInfo) *rootSet {
	if f == nil || info == nil || time.Since(f.finishedAt) > seedMaxAge {
		return nil
	}
	// A directory that keeps its identity is taken to be unchanged. A deleted file whose
	// inode number is reused (ext4 reuses numbers at once) can only add a refusal.
	for _, rs := range f.sets {
		if rs.path == path && rs.done.Load() && rs.info != nil && os.SameFile(rs.info, info) {
			return rs
		}
	}
	return nil
}

// Known reports whether the walk finished within its budget.
func (f *Files) Known() bool {
	select {
	case <-f.done:
		return f.complete
	default:
		return false
	}
}

// HasWithin reports whether info may be one of the files under another name, waiting at
// most wait for a walk that is still running. A file that cannot be a link (another
// device than the directories) is not. When the answer is not known, a file with several
// names is.
func (f *Files) HasWithin(info os.FileInfo, wait time.Duration) bool {
	if f == nil || !info.Mode().IsRegular() || !f.onTheirDevice(info) {
		return false
	}
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-f.done:
		case <-timer.C:
		}
	}
	if found, known := f.Contains(info); known {
		return found
	}
	return multiplyLinked(info)
}

// onTheirDevice reports whether a hard link to one of the files could be info: links
// stay on one device. Unknown devices count as theirs.
func (f *Files) onTheirDevice(info os.FileInfo) bool {
	dev, ok := deviceOf(info)
	return !ok || len(f.devices) == 0 || slices.Contains(f.devices, dev)
}

func (f *Files) walkAll(roots int, stop <-chan struct{}) {
	defer close(f.done)
	w := walker{deadline: time.Now().Add(f.maxTime), budget: f.maxEntries, stop: stop}
	for i, rs := range f.sets {
		if rs.done.Load() {
			continue // read by the walk this one was seeded from
		}
		w.ids = &rs.ids
		var skip []string
		if i >= roots {
			skip = stateSkip()
		}
		w.walk(rs.path, skip)
		if w.exceeded {
			break
		}
		rs.done.Store(true) // published: from here the directory answers for itself
	}
	f.complete = !w.exceeded
	f.finishedAt = time.Now()
}

type walker struct {
	deadline time.Time
	budget   int
	exceeded bool
	ids      *idSet
	stop     <-chan struct{} // closed by StopAll; ends the walk as an exceeded one
}

func (w *walker) stopped() bool {
	select {
	case <-w.stop:
		return true
	default:
		return false
	}
}

// walk adds the regular files below root (links are not followed) to the set, leaving
// out the directories named in skip.
func (w *walker) walk(root string, skip []string) {
	stack := []string{root}
	for len(stack) > 0 && !w.exceeded {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		if w.budget -= len(entries); w.budget < 0 || time.Now().After(w.deadline) || w.stopped() {
			w.exceeded = true
			return
		}
		for _, e := range entries {
			switch {
			case e.IsDir():
				if !slices.Contains(skip, e.Name()) {
					stack = append(stack, filepath.Join(dir, e.Name()))
				}
			case e.Type().IsRegular():
				if fi, err := e.Info(); err == nil {
					w.ids.add(fi)
				}
			}
		}
	}
}
