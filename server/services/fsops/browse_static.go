package fsops

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

const (
	staticTTL = 2 * time.Second
	linkWait  = 150 * time.Millisecond
)

// homeStatics are the parts of a view that cost the most to learn and hardly change:
// the links directly under home and the files inside the credential directories. They
// are kept for staticTTL and reused only while home and every credential directory are
// the same directories with the same modification time. The credential locations
// themselves are resolved on every request.
type homeStatics struct {
	at        time.Time
	home      os.FileInfo
	linkNames []string
	dirs      []entry // credential directories and application state directories
	files     *credfiles.Files
}

var (
	staticsMu    sync.Mutex
	staticsCache = map[string]*homeStatics{} //nolint:gochecknoglobals
)

// resolveCreds describes the credential locations of home that exist, for the request.
func (v *view) resolveCreds(rawHome string, home entry) []entry {
	var out []entry
	for _, c := range credfiles.Paths() {
		for _, base := range []string{filepath.Clean(rawHome), home.path} {
			if e, ok := v.resolveEntry(filepath.Join(base, filepath.FromSlash(c))); ok && !sameAsAny(e.info, out) {
				out = append(out, e)
			}
		}
	}
	return out
}

// loadStatics returns the statics for home, from the cache while it is fresh and valid.
func (v *view) loadStatics(rawHome string, home entry) *homeStatics {
	var dirs, state []entry
	for _, c := range v.creds {
		if c.info.IsDir() {
			dirs = append(dirs, c)
		}
	}
	for _, p := range v.private {
		if p.info.IsDir() {
			state = append(state, p)
		}
	}
	all := append(slices.Clone(dirs), state...)
	key := rawHome + "\x00" + home.path
	staticsMu.Lock()
	defer staticsMu.Unlock()
	if s := staticsCache[key]; s != nil && s.validFor(home, all) {
		return s
	}
	for k, old := range staticsCache { // forget homes nobody has asked about in a while
		if time.Since(old.at) > 10*staticTTL {
			delete(staticsCache, k)
		}
	}
	s := &homeStatics{at: time.Now(), home: home.info, dirs: all, files: v.newFiles(paths(dirs), paths(state))}
	if entries, err := os.ReadDir(home.path); err == nil {
		for _, de := range entries {
			if de.Type()&os.ModeSymlink != 0 && !strings.HasPrefix(de.Name(), ".") {
				s.linkNames = append(s.linkNames, de.Name())
			}
		}
	}
	staticsCache[key] = s
	return s
}

func (s *homeStatics) validFor(home entry, dirs []entry) bool {
	if time.Since(s.at) >= staticTTL || !os.SameFile(s.home, home.info) || !s.home.ModTime().Equal(home.info.ModTime()) ||
		len(dirs) != len(s.dirs) {
		return false
	}
	for i, d := range dirs {
		if !os.SameFile(d.info, s.dirs[i].info) || !d.info.ModTime().Equal(s.dirs[i].info.ModTime()) {
			return false
		}
	}
	return true
}

func paths(entries []entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.path
	}
	return out
}

// isCredentialFile reports whether info is a hard link to a file below a credential or
// state directory. The directories are read once per cache entry, and only when a file
// with several names is asked about; a file added deeper in them is noticed once the
// entry expires (staticTTL).
// The first such file in a request may wait briefly for the directories to be read; the
// rest do not, so a listing of a directory full of linked files cannot add up the waits.
// knownCredentialFile reports whether info is known to be a credential file. While the
// directories are still being read nothing is known, and nothing is hidden: a listing of a
// tree of linked files (a package store) stays whole; reading one that could be a link is
// refused instead.
func (v *view) knownCredentialFile(info os.FileInfo) bool {
	if !info.Mode().IsRegular() {
		return false
	}
	found, known := v.statics.files.Contains(info)
	return known && found
}

func (v *view) isCredentialFile(info os.FileInfo) bool {
	wait := time.Duration(0)
	if !v.waitedForLinks {
		wait, v.waitedForLinks = linkWait, true
	}
	return v.statics.files.HasWithin(info, wait)
}
