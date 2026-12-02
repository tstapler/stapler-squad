// Package credfiles knows which files of a home directory hold credentials: where they
// live, what they are called, and how to recognise one under another name (a link or a
// hard link). It is stdlib only so config and the file services can share one list.
package credfiles

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"
)

// Paths are home-relative locations that hold credentials or application secrets. A
// directory counts with everything below it.
var Paths = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".git-credentials",
	".npmrc", ".pypirc", ".password-store", ".claude", ".claude.json", ".codex", ".gemini",
	".vault-token", ".pgpass", ".my.cnf", ".terraform.d", ".terraformrc", ".m2/settings.xml",
	".cargo/credentials", ".cargo/credentials.toml", ".gem/credentials", ".bash_history", ".zsh_history",
	".python_history", ".psql_history", ".mysql_history", ".node_repl_history",
	".config/gcloud", ".config/gh", ".config/op", ".config/1Password", ".config/rclone",
	".config/sops", ".config/opencode", ".config/google-chrome", ".config/chromium",
	".config/git/credentials", ".config/containers/auth.json", ".config/helm", ".config/doctl",
	".config/Slack", ".config/discord", ".config/BraveSoftware",
	".mozilla", ".local/share/keyrings", "Library/Keychains",
}

// StateDirs are application state directories of home. Their files are never served,
// but a session may be rooted below them, so they do not close their subtree.
var StateDirs = []string{".stapler-squad"}

// Fold reduces a file name the way the file systems that treat several spellings as one
// do: case, invisible format characters, an alternate-data-stream suffix and trailing
// dots and spaces do not tell names apart.
func Fold(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(unicode.ToLower(r))
	}
	folded := b.String()
	if i := strings.IndexByte(folded, ':'); i >= 0 {
		folded = folded[:i]
	}
	return strings.TrimRight(folded, ". ")
}

// Files is the set of regular files below some directories, learned on first use. A hard
// link has no name that points back, so the only way to tell one is to compare file
// identities; that is only done for files that have another name (link count above one).
type Files struct {
	roots []string
	once  sync.Once
	ids   idSet
	// walked is set once the directories have been read.
	walked atomic.Bool
}

// NewFiles describes the files below roots; nothing is read until Has needs it.
func NewFiles(roots []string) *Files { return &Files{roots: slices.Clone(roots)} }

// Has reports whether info is one of the files, under any name. It reads the
// directories (without following links, without a limit) the first time a regular file
// with several names is asked about.
func (f *Files) Has(info os.FileInfo) bool {
	if f == nil || !info.Mode().IsRegular() || !multiplyLinked(info) {
		return false
	}
	f.once.Do(func() {
		f.walked.Store(true)
		for _, root := range f.roots {
			_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
				if err == nil && d.Type().IsRegular() {
					if fi, infoErr := d.Info(); infoErr == nil {
						f.ids.add(fi)
					}
				}
				return nil
			})
		}
	})
	return f.ids.has(info)
}

// Set is the identity of a home directory's credential locations.
type Set struct {
	locations []os.FileInfo
	files     *Files
}

// Load describes the credential locations below home that exist, following links, and
// the application state directory. skip lists entries of Paths to leave out.
func Load(home string, skip ...string) *Set {
	s := &Set{}
	var dirs []string
	for _, rel := range append(slices.Clone(Paths), StateDirs...) {
		if slices.Contains(skip, rel) {
			continue
		}
		path := filepath.Join(home, filepath.FromSlash(rel))
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		s.locations = append(s.locations, fi)
		if real, err := filepath.EvalSymlinks(path); err == nil && fi.IsDir() {
			dirs = append(dirs, real) // WalkDir does not enter a link
		}
	}
	s.files = NewFiles(dirs)
	return s
}

// Has reports whether info is a credential location, or a hard link to a file below one.
func (s *Set) Has(info os.FileInfo) bool {
	return slices.ContainsFunc(s.locations, func(o os.FileInfo) bool { return os.SameFile(info, o) }) || s.files.Has(info)
}

// Covers reports whether path (resolved) is, or lies below, a credential location.
func (s *Set) Covers(path string) bool {
	volume := filepath.VolumeName(path)
	cur := volume + string(filepath.Separator)
	for _, comp := range strings.FieldsFunc(path[len(volume):], func(r rune) bool { return os.IsPathSeparator(uint8(r)) }) {
		cur = filepath.Join(cur, comp)
		if fi, err := os.Stat(cur); err == nil && slices.ContainsFunc(s.locations, func(o os.FileInfo) bool { return os.SameFile(fi, o) }) {
			return true
		}
	}
	return false
}
