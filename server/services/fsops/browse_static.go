package fsops

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	staticTTL        = 2 * time.Second
	credFilesMaxN    = 5000 // files looked at under the credential directories
	credFilesMaxDeep = 6    // directory levels below them
)

// homeStatics are the parts of a view that hardly change and cost the most to learn:
// where the credential locations are, the files inside them, and the links directly
// under home. They are kept for staticTTL and only reused while home is the same
// directory with the same modification time.
type homeStatics struct {
	at          time.Time
	home        os.FileInfo
	creds       []entry
	linkNames   []string
	filesOnce   sync.Once
	credFileSet []os.FileInfo
}

var (
	staticsMu    sync.Mutex
	staticsCache = map[string]*homeStatics{} //nolint:gochecknoglobals
)

// loadStatics returns the statics for home, from the cache while it is fresh and valid.
func (v *view) loadStatics(rawHome string, home entry) *homeStatics {
	key := rawHome + "\x00" + home.path
	staticsMu.Lock()
	defer staticsMu.Unlock()
	if s := staticsCache[key]; s != nil && time.Since(s.at) < staticTTL &&
		os.SameFile(s.home, home.info) && s.home.ModTime().Equal(home.info.ModTime()) {
		return s
	}
	for k, old := range staticsCache { // forget homes nobody has asked about in a while
		if time.Since(old.at) > 10*staticTTL {
			delete(staticsCache, k)
		}
	}
	s := &homeStatics{at: time.Now(), home: home.info}
	for _, c := range credentialPaths {
		for _, base := range []string{filepath.Clean(rawHome), home.path} {
			if e, ok := v.resolveEntry(filepath.Join(base, filepath.FromSlash(c))); ok {
				s.creds = append(s.creds, e)
			}
		}
	}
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

// credentialFiles are the regular files below the credential directories, for the hard
// link check; the walk is bounded in depth and in count, and does not follow links.
func (s *homeStatics) credentialFiles() []os.FileInfo {
	s.filesOnce.Do(func() {
		seen := 0
		for _, c := range s.creds {
			if !c.info.IsDir() {
				continue
			}
			_ = filepath.WalkDir(c.path, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if rel, relErr := filepath.Rel(c.path, path); relErr == nil && strings.Count(rel, string(filepath.Separator)) >= credFilesMaxDeep {
					return filepath.SkipDir
				}
				if !d.Type().IsRegular() {
					return nil
				}
				if seen++; seen > credFilesMaxN {
					return filepath.SkipAll
				}
				if fi, statErr := d.Info(); statErr == nil {
					s.credFileSet = append(s.credFileSet, fi)
				}
				return nil
			})
		}
	})
	return s.credFileSet
}
