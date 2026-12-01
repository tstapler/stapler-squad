package fsops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ErrNotBrowsable is returned for a host path outside the areas the UI may browse.
var ErrNotBrowsable = errors.New("path is outside the browsable directories")

// stateDirName is the application's state directory under home.
const stateDirName = ".stapler-squad"

// credentialPaths are home-relative locations that are never browsable, session
// roots included. Files are matched by identity (os.SameFile), so a link or hard link
// to one is refused too and letter case on a case-insensitive volume does not matter.
var credentialPaths = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".git-credentials",
	".npmrc", ".pypirc", ".password-store", ".claude", ".claude.json", ".codex", ".gemini",
	".vault-token", ".pgpass", ".my.cnf", ".terraform.d", ".terraformrc", ".m2/settings.xml",
	".cargo/credentials", ".cargo/credentials.toml", ".bash_history", ".zsh_history",
	".python_history", ".psql_history", ".mysql_history", ".node_repl_history",
	".config/gcloud", ".config/gh", ".config/op", ".config/1Password", ".config/rclone",
	".config/sops", ".config/opencode", ".config/google-chrome", ".config/chromium",
	".mozilla", ".local/share/keyrings", "Library/Keychains",
}

// homeDotAllowed are the dot entries directly under home that may be browsed; every
// other one is closed.
var homeDotAllowed = [][]string{{".dotfiles"}, {".config", "nvim"}, {".vim"}}

// homeClosedNames are non-dot entries directly under home that hold application data.
var homeClosedNames = []string{"Library", "AppData"}

// systemTrees and sharedDirs are never accepted as session roots: nothing under the
// first, nor the second themselves (a project inside them is fine).
var (
	systemTrees = []string{"/etc", "/proc", "/sys", "/dev", "/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/boot", "/root", "/run", "/private/etc"}
	sharedDirs  = []string{"/", "/tmp", "/var", "/var/tmp", "/home", "/Users", "/mnt", "/media", "/opt", "/srv", "/private", "/private/tmp", "/private/var"}
)

// BrowsePolicy decides which host paths the file browser and path pickers may
// reach: the home directory (dot entries closed except a few, credential locations
// and application state excluded) plus Roots and the targets of links directly under
// home. Symlinks are resolved before the decision. The zero value allows the home
// directory only.
type BrowsePolicy struct {
	// Home overrides os.UserHomeDir.
	Home string
	// Roots returns further allowed directories (session workspaces, attachments).
	// A root that is a system directory, a credential location or application
	// state, or that contains application state, is ignored.
	Roots func() []string
	// PrivateDirs are application state directories, closed except for Roots inside them.
	PrivateDirs []string
}

// BrowsedPath is an allowed path, symlinks resolved, as a root and a relative part.
type BrowsedPath struct {
	Root string
	Rel  string
}

// Abs returns the resolved absolute path.
func (b BrowsedPath) Abs() string { return filepath.Join(b.Root, b.Rel) }

// Resolve returns where path really is, or ErrNotBrowsable. path may not exist yet
// and may not contain "..".
func (p BrowsePolicy) Resolve(path string) (BrowsedPath, error) {
	v, err := newView(p)
	if err != nil {
		return BrowsedPath{}, err
	}
	return v.browse(path)
}

// Listing returns where to read dir from and which entry names may be shown. A
// directory that only leads to an allowed area shows just the entries on the way.
func (p BrowsePolicy) Listing(dir string) (string, func(name string) bool, error) {
	v, err := newView(p)
	if err != nil {
		return "", nil, err
	}
	return v.listing(dir)
}

type entry struct {
	path string
	info os.FileInfo
}

// view is one request's picture of the policy: what the areas are right now, with
// every file system answer remembered for the length of the request.
type view struct {
	home, roots, private, creds []entry // home holds one entry
	stats                       map[string]os.FileInfo
	targetAnc                   []os.FileInfo
	credFiles                   []os.FileInfo
	credFilesRead               bool
}

func newView(p BrowsePolicy) (*view, error) {
	rawHome := p.Home
	if rawHome == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		rawHome = h
	}
	v := &view{stats: map[string]os.FileInfo{}}
	home, ok := v.resolveEntry(filepath.Clean(rawHome))
	if !ok {
		return nil, fmt.Errorf("home directory %q is unavailable", rawHome)
	}
	v.home = []entry{home}
	for _, d := range append([]string{filepath.Join(home.path, stateDirName)}, p.PrivateDirs...) {
		if e, ok := v.resolveEntry(filepath.Clean(d)); ok {
			v.private = append(v.private, e)
		}
	}
	for _, c := range credentialPaths {
		for _, base := range []string{filepath.Clean(rawHome), home.path} {
			if e, ok := v.resolveEntry(filepath.Join(base, filepath.FromSlash(c))); ok {
				v.creds = append(v.creds, e)
			}
		}
	}
	if p.Roots != nil {
		for _, r := range p.Roots() {
			v.addRoot(r)
		}
	}
	v.addHomeLinkTargets(home)
	for _, t := range append([]entry{home}, v.roots...) {
		for _, a := range v.ancestors(t.path) {
			v.targetAnc = append(v.targetAnc, a.info)
		}
	}
	return v, nil
}

func (v *view) stat(path string) os.FileInfo {
	if fi, seen := v.stats[path]; seen {
		return fi
	}
	fi, err := os.Stat(path)
	if err != nil {
		fi = nil
	}
	v.stats[path] = fi
	return fi
}

// resolveEntry resolves path's links and describes what it names, when that exists.
func (v *view) resolveEntry(path string) (entry, bool) {
	real, err := resolveLinks(osLinks{}, path)
	if err != nil {
		return entry{}, false
	}
	fi := v.stat(real)
	return entry{real, fi}, fi != nil
}

// ancestors lists the existing directories from the root down to path (itself included).
func (v *view) ancestors(path string) []entry {
	volume := filepath.VolumeName(path)
	cur := volume + string(filepath.Separator)
	var out []entry
	if fi := v.stat(cur); fi != nil {
		out = append(out, entry{cur, fi})
	}
	for _, comp := range splitPathParts(path[len(volume):]) {
		cur = filepath.Join(cur, comp)
		fi := v.stat(cur)
		if fi == nil {
			break
		}
		out = append(out, entry{cur, fi})
	}
	return out
}

// indexOf finds the ancestor that is the same file as fi, or -1.
func indexOf(anc []entry, fi os.FileInfo) int {
	return slices.IndexFunc(anc, func(a entry) bool { return os.SameFile(a.info, fi) })
}

func sameAsAny(fi os.FileInfo, list []entry) bool {
	return slices.ContainsFunc(list, func(e entry) bool { return os.SameFile(fi, e.info) })
}

// addRoot accepts dir as a session root unless it is a system or shared directory,
// a credential location, or application state or a parent of it.
func (v *view) addRoot(dir string) {
	if !filepath.IsAbs(dir) {
		return
	}
	if e, ok := v.resolveEntry(filepath.Clean(dir)); ok {
		v.acceptRoot(e)
	}
}

func (v *view) acceptRoot(e entry) {
	if !e.info.IsDir() || v.systemRoot(e) || v.denied(e.path, v.ancestors(e.path)) {
		return
	}
	for _, p := range v.private {
		if indexOf(v.ancestors(p.path), e.info) >= 0 {
			return
		}
	}
	if !sameAsAny(e.info, v.roots) {
		v.roots = append(v.roots, e)
	}
}

func (v *view) systemRoot(e entry) bool {
	anc := v.ancestors(e.path)
	for _, tree := range systemTrees {
		if fi := v.stat(tree); fi != nil && indexOf(anc, fi) >= 0 {
			return true
		}
	}
	for _, dir := range sharedDirs {
		if fi := v.stat(dir); fi != nil && os.SameFile(fi, e.info) {
			return true
		}
	}
	return false
}

// addHomeLinkTargets accepts where the non-dot links directly under home lead (a
// ~/code kept on another disk), under the same refusals as a session root.
func (v *view) addHomeLinkTargets(home entry) {
	entries, err := os.ReadDir(home.path)
	if err != nil {
		return
	}
	for _, de := range entries {
		if de.Type()&os.ModeSymlink == 0 || strings.HasPrefix(de.Name(), ".") {
			continue
		}
		// A target inside home is already judged by the home rules.
		if e, ok := v.resolveEntry(filepath.Join(home.path, de.Name())); ok && indexOf(v.ancestors(e.path), home.info) < 0 {
			v.acceptRoot(e)
		}
	}
}

// denied reports whether real, or a directory above it, is a credential location
// (itself, a link or hard link to one) or real is named like an environment file.
func (v *view) denied(real string, anc []entry) bool {
	for _, a := range anc {
		if sameAsAny(a.info, v.creds) {
			return true
		}
	}
	for _, comp := range splitPathParts(real) {
		if lower := strings.ToLower(comp); lower == ".env" || strings.HasPrefix(lower, ".env.") || strings.HasSuffix(lower, ".env") {
			return true
		}
	}
	if n := len(anc); n > 0 && anc[n-1].path == real && anc[n-1].info.Mode().IsRegular() {
		for _, fi := range v.credentialFiles() {
			if os.SameFile(anc[n-1].info, fi) {
				return true
			}
		}
	}
	return false
}

// credentialFiles are the files directly inside the credential directories, for the
// hard link check.
func (v *view) credentialFiles() []os.FileInfo {
	if v.credFilesRead {
		return v.credFiles
	}
	v.credFilesRead = true
	for _, c := range v.creds {
		if !c.info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(c.path)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if fi := v.stat(filepath.Join(c.path, de.Name())); fi != nil && fi.Mode().IsRegular() {
				v.credFiles = append(v.credFiles, fi)
			}
		}
	}
	return v.credFiles
}

// clean requires an absolute path without ".." and resolves its links.
func (v *view) clean(path string) (string, error) {
	if !filepath.IsAbs(path) || slices.Contains(splitPathParts(path), "..") {
		return "", ErrNotBrowsable
	}
	return resolveLinks(osLinks{}, path)
}

func (v *view) browse(path string) (BrowsedPath, error) {
	real, err := v.clean(path)
	if err != nil {
		return BrowsedPath{}, err
	}
	anc := v.ancestors(real)
	if v.denied(real, anc) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	match := -1 // the innermost allowed area on the way down
	for _, r := range v.roots {
		match = max(match, indexOf(anc, r.info))
	}
	if match < 0 {
		match = indexOf(anc, v.home[0].info)
	}
	if match < 0 {
		return BrowsedPath{}, ErrNotBrowsable
	}
	for _, p := range v.private {
		if indexOf(anc, p.info) >= match {
			return BrowsedPath{}, ErrNotBrowsable
		}
	}
	if h := indexOf(anc, v.home[0].info); h >= match && homeEntryClosed(splitPathParts(real[len(anc[h].path):])) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	rel, err := filepath.Rel(anc[match].path, real)
	if err != nil {
		return BrowsedPath{}, ErrNotBrowsable
	}
	return BrowsedPath{Root: anc[match].path, Rel: rel}, nil
}

// homeEntryClosed reports whether the first entry under home (comps are the
// components below it) is closed.
func homeEntryClosed(comps []string) bool {
	if len(comps) == 0 {
		return false
	}
	if slices.ContainsFunc(homeClosedNames, func(n string) bool { return strings.EqualFold(n, comps[0]) }) {
		return true
	}
	if !strings.HasPrefix(comps[0], ".") {
		return false
	}
	return !slices.ContainsFunc(homeDotAllowed, func(allowed []string) bool {
		return len(comps) >= len(allowed) && slices.EqualFunc(allowed, comps[:len(allowed)], strings.EqualFold)
	})
}

func (v *view) listing(dir string) (string, func(string) bool, error) {
	if b, err := v.browse(dir); err == nil {
		return b.Abs(), v.showUnder(b.Abs()), nil
	} else if !errors.Is(err, ErrNotBrowsable) {
		return "", nil, err
	}
	real, err := v.clean(dir)
	if err != nil {
		return "", nil, err
	}
	anc := v.ancestors(real)
	if len(anc) == 0 || anc[len(anc)-1].path != real || v.denied(real, anc) ||
		!slices.ContainsFunc(v.targetAnc, func(fi os.FileInfo) bool { return os.SameFile(fi, anc[len(anc)-1].info) }) {
		return "", nil, ErrNotBrowsable
	}
	return real, func(name string) bool {
		child := filepath.Join(real, name)
		fi := v.stat(child)
		if fi == nil {
			return false
		}
		if slices.ContainsFunc(v.targetAnc, func(t os.FileInfo) bool { return os.SameFile(t, fi) }) {
			return true
		}
		_, err := v.browse(child)
		return err == nil
	}, nil
}

// showUnder filters what a listing of dir shows: the closed entries directly under
// home stay out of sight.
func (v *view) showUnder(dir string) func(string) bool {
	if fi := v.stat(dir); fi == nil || !os.SameFile(fi, v.home[0].info) {
		return func(string) bool { return true }
	}
	return func(name string) bool { return !homeEntryClosed([]string{name}) }
}
