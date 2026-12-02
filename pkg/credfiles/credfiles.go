// Package credfiles knows which files of a home directory hold credentials: where they
// live, what they are called, and how to recognise one under another name (a link or a
// hard link). It is stdlib only so config and the file services can share one list.
package credfiles

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Paths are home-relative locations that hold credentials or application secrets. A
// directory counts with everything below it.
var Paths = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".git-credentials",
	".npmrc", ".pypirc", ".password-store", ".claude", ".claude.json", ".codex", ".gemini",
	".vault-token", ".pgpass", ".my.cnf", ".terraform.d", ".terraformrc", ".m2/settings.xml",
	".cargo/credentials", ".cargo/credentials.toml", ".bash_history", ".zsh_history",
	".python_history", ".psql_history", ".mysql_history", ".node_repl_history",
	".config/gcloud", ".config/gh", ".config/op", ".config/1Password", ".config/rclone",
	".config/sops", ".config/opencode", ".config/google-chrome", ".config/chromium",
	".mozilla", ".local/share/keyrings", "Library/Keychains",
}

// Names are file names that hold secrets wherever they are found.
var Names = []string{
	".npmrc", ".pypirc", ".netrc", ".git-credentials", ".envrc", "credentials",
	"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "kubeconfig",
}

var (
	keyNames       = []string{"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "kubeconfig"}
	secretSuffixes = []string{".pem", ".key", ".p12", ".pfx", ".ppk", ".jks", ".keystore", ".kdbx"}
	credExtensions = []string{".json", ".toml", ".yaml", ".yml", ".ini", ".xml"}
	shortName      = regexp.MustCompile(`^([^~.]{1,6})~[0-9]+(\.[^.]*)?$`)
	shortStems     = stems()
)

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

// IsEnvName reports whether the folded name is an environment file: .env, .env.local, prod.env.
func IsEnvName(folded string) bool {
	return folded == ".env" || strings.HasPrefix(folded, ".env.") || strings.HasSuffix(folded, ".env")
}

// SecretName reports whether a path whose components are comps names a secret file: an
// environment file anywhere along it, or a credential file name (also with a backup or
// per-account suffix, or a key or certificate extension) at its end.
func SecretName(comps []string) bool {
	for i, comp := range comps {
		folded := Fold(comp)
		if IsEnvName(folded) || shortEnv(folded) || (i == len(comps)-1 && credentialName(folded)) {
			return true
		}
	}
	return false
}

func credentialName(f string) bool {
	if slices.Contains(Names, f) || slices.ContainsFunc(secretSuffixes, func(s string) bool { return strings.HasSuffix(f, s) }) {
		return true
	}
	for _, k := range keyNames {
		if f == k || (strings.HasPrefix(f, k) && len(f) > len(k) && strings.ContainsRune(".-_", rune(f[len(k)])) &&
			!strings.HasSuffix(f, ".pub")) {
			return true
		}
	}
	for _, ext := range credExtensions {
		if f == "credentials"+ext {
			return true
		}
	}
	if strings.HasSuffix(f, ".kubeconfig") {
		return true
	}
	if m := shortName.FindStringSubmatch(f); m != nil {
		return slices.Contains(shortStems, m[1])
	}
	return false
}

// shortEnv recognises the 8.3 short name of an environment file (ENV~1, ENV~1.LOC).
func shortEnv(f string) bool {
	m := shortName.FindStringSubmatch(f)
	return m != nil && m[1] == "env"
}

// stems are what the 8.3 short names of the credential names start with.
func stems() []string {
	var out []string
	for _, n := range Names {
		s := strings.ReplaceAll(strings.TrimLeft(n, "."), ".", "")
		out = append(out, s[:min(len(s), 6)])
	}
	return out
}

// WalkLimits bounds Walk.
type WalkLimits struct {
	// PerDir is how many files are looked at below each root (shallow ones first).
	PerDir int
	// Depth is how many directory levels below a root are entered.
	Depth int
}

// DefaultWalk suits credential directories: a browser profile has tens of thousands of
// files, and its shallow ones are the ones that matter.
var DefaultWalk = WalkLimits{PerDir: 5000, Depth: 6}

// Walk returns the regular files below the directories in roots, breadth first and
// without following links. Each root has its own budget, so one large directory cannot
// hide the files of the next.
func Walk(roots []string, lim WalkLimits) []os.FileInfo {
	var out []os.FileInfo
	for _, root := range roots {
		out = append(out, walkOne(root, lim)...)
	}
	return out
}

func walkOne(root string, lim WalkLimits) []os.FileInfo {
	var out []os.FileInfo
	level := []string{root}
	for depth := 0; depth <= lim.Depth && len(level) > 0; depth++ {
		var next []string
		for _, dir := range level {
			var subdirs []string
			out, subdirs = scanDir(dir, out, lim.PerDir)
			next = append(next, subdirs...)
			if len(out) >= lim.PerDir {
				return out
			}
		}
		level = next
	}
	return out
}

// scanDir appends the regular files of dir to files, up to limit, and returns its subdirectories.
func scanDir(dir string, files []os.FileInfo, limit int) ([]os.FileInfo, []string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return files, nil
	}
	var subdirs []string
	for _, e := range entries {
		if e.IsDir() {
			subdirs = append(subdirs, filepath.Join(dir, e.Name()))
			continue
		}
		if !e.Type().IsRegular() || len(files) >= limit {
			continue
		}
		if fi, err := e.Info(); err == nil {
			files = append(files, fi)
		}
	}
	return files, subdirs
}

// Set is the identity of a home directory's credential locations.
type Set struct {
	locations []os.FileInfo
	files     []os.FileInfo
}

// Load describes the credential locations below home that exist, following links, and
// the files below the directories among them. skip lists entries of Paths to leave out.
func Load(home string, skip ...string) *Set {
	s := &Set{}
	var dirs []string
	for _, rel := range Paths {
		if slices.Contains(skip, rel) {
			continue
		}
		path := filepath.Join(home, filepath.FromSlash(rel))
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		s.locations = append(s.locations, fi)
		if fi.IsDir() {
			dirs = append(dirs, path)
		}
	}
	s.files = Walk(dirs, DefaultWalk)
	return s
}

// Has reports whether info is a credential location or a file below one, whatever it
// is called (a link or hard link to it included).
func (s *Set) Has(info os.FileInfo) bool {
	for _, group := range [][]os.FileInfo{s.locations, s.files} {
		if slices.ContainsFunc(group, func(o os.FileInfo) bool { return os.SameFile(info, o) }) {
			return true
		}
	}
	return false
}
