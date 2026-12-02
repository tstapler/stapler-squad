package fsops

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

const staticTTL = 2 * time.Second

// homeStatics are the parts of a view that cost the most to learn and hardly change:
// the links directly under home and the files inside the credential directories. They
// are kept for staticTTL and reused only while home and every credential directory are
// the same directories with the same modification time. The credential locations
// themselves are resolved on every request.
type homeStatics struct {
	at        time.Time
	home      os.FileInfo
	linkNames []string
	credDirs  []entry

	filesOnce sync.Once
	files     []os.FileInfo
}

var (
	staticsMu    sync.Mutex
	staticsCache = map[string]*homeStatics{} //nolint:gochecknoglobals
)

// resolveCreds describes the credential locations of home that exist, for the request.
func (v *view) resolveCreds(rawHome string, home entry) []entry {
	var out []entry
	for _, c := range credfiles.Paths {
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
	var dirs []entry
	for _, c := range v.creds {
		if c.info.IsDir() {
			dirs = append(dirs, c)
		}
	}
	key := rawHome + "\x00" + home.path
	staticsMu.Lock()
	defer staticsMu.Unlock()
	if s := staticsCache[key]; s != nil && s.validFor(home, dirs) {
		return s
	}
	for k, old := range staticsCache { // forget homes nobody has asked about in a while
		if time.Since(old.at) > 10*staticTTL {
			delete(staticsCache, k)
		}
	}
	s := &homeStatics{at: time.Now(), home: home.info, credDirs: dirs}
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
		len(dirs) != len(s.credDirs) {
		return false
	}
	for i, d := range dirs {
		if !os.SameFile(d.info, s.credDirs[i].info) || !d.info.ModTime().Equal(s.credDirs[i].info.ModTime()) {
			return false
		}
	}
	return true
}

// credentialFiles are the regular files below the credential directories, for the hard
// link check. Each directory has its own budget and shallow files come first.
func (s *homeStatics) credentialFiles() []os.FileInfo {
	s.filesOnce.Do(func() {
		paths := make([]string, len(s.credDirs))
		for i, d := range s.credDirs {
			paths[i] = d.path
		}
		s.files = credfiles.Walk(paths, credfiles.DefaultWalk)
	})
	return s.files
}
