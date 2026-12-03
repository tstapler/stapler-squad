// Package credfiles knows which files of a home directory hold credentials: where they
// live, what they are called, and how to recognise one under another name (a link or a
// hard link). It is stdlib only so config and the file services can share one list.
package credfiles

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Paths are home-relative locations that hold credentials or application secrets. A
// directory counts with everything below it.
func Paths() []string {
	return []string{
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
}

// StateDirs are application state directories of home. Their files are never served,
// but a session may be rooted below them, so they do not close their subtree.
func StateDirs() []string { return []string{".stapler-squad"} }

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

// InCredentialPath reports whether a slash- or OS-separated path relative to some root
// (a dotfiles repository, say) contains one of Paths at any depth: the credential
// directories a dotfiles manager keeps are laid out as in home.
// skip lists entries of Paths that do not count (the dotfiles of the tool that asks).
func InCredentialPath(rel string, skip ...string) bool {
	comps := strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == filepath.Separator })
	for i := range comps {
		for _, p := range Paths() {
			if slices.Contains(skip, p) {
				continue
			}
			want := strings.Split(p, "/")
			if i+len(want) <= len(comps) && slices.EqualFunc(want, comps[i:i+len(want)], func(a, b string) bool { return Fold(a) == Fold(b) }) {
				return true
			}
		}
	}
	return false
}

// Set is the identity of a home directory's credential locations.
type Set struct {
	locations []os.FileInfo
	files     *Files
}

// Load describes the credential locations below home that exist, following links, and
// the application state directory. skip lists entries of Paths to leave out. The files
// below them are read only when a hard link needs checking, and shared between callers.
func Load(home string, skip ...string) *Set { return load(home, nil, skip) }

// LoadWith is Load without the shared cache and with explicit options (tests).
func LoadWith(home string, o Options, skip ...string) *Set { return load(home, &o, skip) }

func load(home string, o *Options, skip []string) *Set {
	s := &Set{}
	var dirs, state []string
	for _, rel := range append(Paths(), StateDirs()...) {
		if slices.Contains(skip, rel) {
			continue
		}
		path := filepath.Join(home, filepath.FromSlash(rel))
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		s.locations = append(s.locations, fi)
		if real, err := filepath.EvalSymlinks(path); err == nil && fi.IsDir() { // a walk does not enter a link
			if slices.Contains(StateDirs(), rel) {
				state = append(state, real)
			} else {
				dirs = append(dirs, real)
			}
		}
	}
	if o != nil {
		s.files = startFiles(dirs, state, *o)
	} else {
		s.files = NewFiles(dirs, state...)
	}
	return s
}

// Known reports whether the files below the credential locations are known, so that
// answers about a file do not depend on its link count.
func (s *Set) Known() bool { return s.files.Known() }

// SingleName reports whether the file has exactly one name (where link counts are read).
func SingleName(info os.FileInfo) bool { return !multiplyLinked(info) }

// Has reports whether info is a credential location, or a hard link to a file below one.
// It never waits for the files to be read: a file with several names is refused until
// they are known.
func (s *Set) Has(info os.FileInfo) bool {
	return slices.ContainsFunc(s.locations, func(o os.FileInfo) bool { return os.SameFile(info, o) }) || s.files.HasWithin(info, 0)
}

// Ready waits at most wait for the files below the credential locations to be known and
// reports whether they are (exactly, within the walk's budget).
func (s *Set) Ready(wait time.Duration) bool { return s.files.Ready(wait) }

// WaitOnce is Files.WaitOnce for the credential files of a home directory.
func (s *Set) WaitOnce(wait time.Duration) bool { return s.files.WaitOnce(wait) }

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
