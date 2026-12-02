package credfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Files is the set of regular files below some directories. A hard link has no name that
// points back, so the only way to tell one is to compare file identities; that is only
// done for files that have another name (link count above one), and the directories are
// read in the background, once, within a time and entry budget. Until they have been
// read, or when the budget ran out, a file with several names counts as one of them:
// the answer fails closed.
type Files struct {
	roots, state []string
	maxEntries   int
	maxTime      time.Duration

	startOnce sync.Once
	done      chan struct{}
	// ids and complete are written before done is closed and only read after.
	ids      idSet
	complete bool
}

const (
	// walkEntries and walkTime bound one walk: well above a large browser profile, far
	// below anything that would hold a request or a process hostage.
	walkEntries = 3_000_000
	walkTime    = 45 * time.Second
	// defaultWait is how long a request waits for a walk it started.
	defaultWait = 150 * time.Millisecond
	filesTTL    = time.Minute
)

// stateSkip are the directories of the state directory that hold user content (session
// worktrees, attachments) rather than application state.
func stateSkip() []string { return []string{"worktrees", "attachments", "uploads"} }

func newFiles(roots, state []string) *Files {
	return &Files{
		roots: slices.Clone(roots), state: slices.Clone(state),
		maxEntries: walkEntries, maxTime: walkTime, done: make(chan struct{}),
	}
}

type cachedFiles struct {
	files *Files
	at    time.Time
	sig   []os.FileInfo
}

var (
	filesMu    sync.Mutex                  //nolint:gochecknoglobals // process-wide cache of directory walks
	filesCache = map[string]*cachedFiles{} //nolint:gochecknoglobals // guarded by filesMu
)

// NewFiles describes the files below roots, and the application files of the state
// directories (not their session worktrees and attachments). The result is shared for a
// minute between callers asking for the same directories, as long as each directory is
// the same one with the same modification time; nothing is read until HasWithin needs it.
// A file created deeper in a directory, and hard linked, within that minute is not known.
func NewFiles(roots []string, state ...string) *Files {
	key := strings.Join(roots, "\x00") + "\x01" + strings.Join(state, "\x00")
	var sig []os.FileInfo
	for _, d := range slices.Concat(roots, state) {
		if fi, err := os.Stat(d); err == nil {
			sig = append(sig, fi)
		}
	}
	filesMu.Lock()
	defer filesMu.Unlock()
	if c := filesCache[key]; c != nil && time.Since(c.at) < filesTTL && sameSignature(c.sig, sig) {
		return c.files
	}
	for k, old := range filesCache {
		if time.Since(old.at) > 10*filesTTL {
			delete(filesCache, k)
		}
	}
	f := newFiles(roots, state)
	filesCache[key] = &cachedFiles{files: f, at: time.Now(), sig: sig}
	return f
}

func sameSignature(a, b []os.FileInfo) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !os.SameFile(a[i], b[i]) || !a[i].ModTime().Equal(b[i].ModTime()) {
			return false
		}
	}
	return true
}

// Has is HasWithin with the default wait.
func (f *Files) Has(info os.FileInfo) bool { return f.HasWithin(info, defaultWait) }

// HasWithin reports whether info may be one of the files under another name. A file with
// one name is not. For a file with several, it starts the walk if it has not started,
// waits at most wait for it, and says yes when the answer is not known yet or the walk
// ran out of budget.
func (f *Files) HasWithin(info os.FileInfo, wait time.Duration) bool {
	if f == nil || !info.Mode().IsRegular() || !multiplyLinked(info) {
		return false
	}
	f.startOnce.Do(func() { go f.walkAll() })
	if wait > 0 {
		timer := time.NewTimer(wait)
		defer timer.Stop()
		select {
		case <-f.done:
		case <-timer.C:
		}
	}
	select {
	case <-f.done:
		return !f.complete || f.ids.has(info)
	default:
		return true
	}
}

func (f *Files) walkAll() {
	defer close(f.done)
	w := walker{deadline: time.Now().Add(f.maxTime), budget: f.maxEntries, ids: &f.ids}
	for _, root := range f.roots {
		w.walk(root, false)
	}
	for _, root := range f.state {
		w.walk(root, true)
	}
	f.complete = !w.exceeded
}

type walker struct {
	deadline time.Time
	budget   int
	exceeded bool
	ids      *idSet
}

// walk adds the regular files below root (links are not followed) to the set, leaving
// out the user-content directories of a state directory.
func (w *walker) walk(root string, state bool) {
	stack := []string{root}
	for len(stack) > 0 && !w.exceeded {
		dir := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		if w.budget -= len(entries); w.budget < 0 || time.Now().After(w.deadline) {
			w.exceeded = true
			return
		}
		for _, e := range entries {
			switch {
			case e.IsDir():
				if !state || !slices.Contains(stateSkip(), e.Name()) {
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
