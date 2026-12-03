package fsops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

// maxBrowsePath is the longest path looked at; longer ones cannot exist on the systems supported.
const maxBrowsePath = 4096

// ErrNotDir is returned when a directory was asked for and something else is there.
var ErrNotDir = errors.New("not a directory")

// ErrNotBrowsable is returned for a host path outside the areas the UI may browse.
var ErrNotBrowsable = errors.New("path is outside the browsable directories")

// stateDirName is the application's state directory under home.
const stateDirName = ".stapler-squad"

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
	// ExtraRoots returns more allowed directories that need no ownership by the current
	// user (a mount of a file system without Unix owners). The default reads the
	// STAPLER_SQUAD_BROWSE_ROOTS environment variable, a list of directories separated by
	// the OS path-list separator. System directories and credential locations stay refused.
	ExtraRoots func() []string

	// Set by tests.
	newFiles  func(roots, state []string) *credfiles.Files
	userTrees []string
	owned     func(os.FileInfo) bool
	system    []string
	media     []string
}

// extraRootsEnv names the environment variable behind the default BrowsePolicy.ExtraRoots.
const extraRootsEnv = "STAPLER_SQUAD_BROWSE_ROOTS"

func envExtraRoots() []string {
	var out []string
	for _, r := range filepath.SplitList(os.Getenv(extraRootsEnv)) {
		if r != "" {
			out = append(out, r)
		}
	}
	return out
}

// BrowsedPath is an allowed path, symlinks resolved, as a root and a relative part,
// with the identity of both as they were when the policy decided.
type BrowsedPath struct {
	Root string
	Rel  string

	rootInfo os.FileInfo
	info     os.FileInfo // nil when the path did not exist
	files    *credfiles.Files
}

// Abs returns the resolved absolute path.
func (b BrowsedPath) Abs() string { return filepath.Join(b.Root, b.Rel) }

// ListedDir is a directory the policy lets the caller list, and which of its entries
// may be shown.
type ListedDir struct {
	// Dir is the resolved directory.
	Dir string
	// Show says whether an entry of the directory may be shown.
	Show func(name string) bool

	rooted BrowsedPath // the decision, when the directory is inside an allowed area
	inside bool
	info   os.FileInfo
}

// IsDir reports whether what the policy decided on is a directory.
func (d ListedDir) IsDir() bool { return d.info != nil && d.info.IsDir() }

// Open opens the directory that was decided on, for reading its entries. Only a
// directory is opened, without waiting on anything else that has taken its place, and
// it is refused when what is found there now is not that same directory.
func (d ListedDir) Open() (*os.File, error) {
	if d.info == nil {
		return nil, os.ErrNotExist
	}
	if !d.info.IsDir() {
		return nil, ErrNotDir
	}
	var f *os.File
	var err error
	if d.inside {
		f, err = d.openInside()
	} else {
		f, err = os.OpenFile(d.Dir, os.O_RDONLY|openDirFlags, 0)
	}
	if err != nil {
		return nil, err
	}
	if opened, statErr := f.Stat(); statErr != nil || !os.SameFile(opened, d.info) {
		_ = f.Close()
		return nil, ErrChanged
	}
	return f, nil
}

func (d ListedDir) openInside() (*os.File, error) {
	root, err := d.rooted.openRoot()
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	rel := d.rooted.Rel
	if rel == "" {
		rel = "."
	}
	return root.OpenFile(rel, os.O_RDONLY|openDirFlags, 0)
}

// Prewarm starts reading the credential directories, so that the first request finds them
// known.
func (p BrowsePolicy) Prewarm() {
	_, _ = newView(p)
}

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
func (p BrowsePolicy) Listing(dir string) (ListedDir, error) {
	v, err := newView(p)
	if err != nil {
		return ListedDir{}, err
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
	home, roots, private []entry // home holds one entry
	statics              *homeStatics
	stats                map[string]os.FileInfo
	targetAnc            []os.FileInfo
	userTrees            []string
	owned                func(os.FileInfo) bool
	system, media        []string
	creds                []entry // the credential locations that exist
	waitedForLinks       bool
	newFiles             func(roots, state []string) *credfiles.Files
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
	v := &view{stats: map[string]os.FileInfo{}, userTrees: p.userTrees, owned: p.owned, system: p.system, media: p.media}
	v.newFiles = p.newFiles
	if v.newFiles == nil {
		v.newFiles = func(roots, state []string) *credfiles.Files { return credfiles.NewFiles(roots, state...) }
	}
	if v.system == nil {
		v.system = systemTrees
	}
	if v.media == nil {
		v.media = removableMediaTrees()
	}
	if v.userTrees == nil {
		v.userTrees = defaultUserTrees
	}
	if v.owned == nil {
		v.owned = ownedByCurrentUser
	}
	home, ok := v.resolveEntry(filepath.Clean(rawHome))
	if !ok {
		return nil, fmt.Errorf("home directory %q is unavailable", rawHome)
	}
	v.home = []entry{home}
	v.creds = v.resolveCreds(rawHome, home)
	for _, d := range append([]string{filepath.Join(home.path, stateDirName)}, p.PrivateDirs...) {
		if e, ok := v.resolveEntry(filepath.Clean(d)); ok {
			v.private = append(v.private, e)
		}
	}
	v.statics = v.loadStatics(rawHome, home)
	if p.Roots != nil {
		for _, r := range p.Roots() {
			v.addRoot(r)
		}
	}
	extra := p.ExtraRoots
	if extra == nil {
		extra = envExtraRoots
	}
	for _, r := range extra() {
		v.addRoot(r)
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
	resolved, err := resolveLinks(osLinks{}, path)
	if err != nil {
		return entry{}, false
	}
	fi := v.stat(resolved)
	return entry{resolved, fi}, fi != nil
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
	if v.underMedia(e) {
		return false
	}
	for _, tree := range v.system {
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
// ~/code kept on another disk), under the same refusals as a session root, and only
// for directories of the current user outside the other users' homes.
func (v *view) addHomeLinkTargets(home entry) {
	for _, name := range v.statics.linkNames {
		e, ok := v.resolveEntry(filepath.Join(home.path, name))
		if !ok || indexOf(v.ancestors(e.path), home.info) >= 0 { // inside home: judged by the home rules
			continue
		}
		if !v.ownedOrMounted(e) || v.inUserTrees(e) {
			continue
		}
		v.acceptRoot(e)
	}
}

// underMedia reports whether e is below a mount point of the current user's removable media.
func (v *view) underMedia(e entry) bool {
	anc := v.ancestors(e.path)
	for _, tree := range v.media {
		if fi := v.stat(tree); fi != nil && indexOf(anc, fi) >= 0 && !os.SameFile(fi, e.info) {
			return true
		}
	}
	return false
}

// ownedOrMounted accepts a directory of the current user, and one on the user's
// removable media or under /mnt that the user may write to: the file systems there often
// report another owner. Anything else is covered by ExtraRoots.
func (v *view) ownedOrMounted(e entry) bool {
	if v.owned(e.info) {
		return true
	}
	if v.underMedia(e) {
		return writableByCurrentUser(e.path)
	}
	if fi := v.stat("/mnt"); fi != nil && indexOf(v.ancestors(e.path), fi) >= 0 && !os.SameFile(fi, e.info) {
		return writableByCurrentUser(e.path)
	}
	return false
}

func (v *view) inUserTrees(e entry) bool {
	anc := v.ancestors(e.path)
	for _, tree := range v.userTrees {
		if fi := v.stat(tree); fi != nil && indexOf(anc, fi) >= 0 {
			return true
		}
	}
	return false
}

// denied reports whether real, or a directory above it, is a credential location
// (itself, a link or hard link to one), or real is named like a secret file.
func (v *view) denied(real string, anc []entry) bool {
	for _, a := range anc {
		if sameAsAny(a.info, v.creds) {
			return true
		}
	}
	if credfiles.SecretPath(splitPathParts(real), v.strict(real)) {
		return true
	}
	if n := len(anc); n > 0 && anc[n-1].path == real && anc[n-1].info.Mode().IsRegular() {
		return v.isCredentialFile(anc[n-1].info)
	}
	return false
}

// clean requires an absolute path without ".." and resolves its links.
func (v *view) clean(path string) (string, error) {
	if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) || len(path) > maxBrowsePath ||
		slices.Contains(splitPathParts(path), "..") {
		return "", ErrNotBrowsable
	}
	return resolveLinks(osLinks{}, path)
}

func (v *view) browse(path string) (BrowsedPath, error) {
	resolved, err := v.clean(path)
	if err != nil {
		return BrowsedPath{}, err
	}
	anc := v.ancestors(resolved)
	if v.denied(resolved, anc) {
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
	if h := indexOf(anc, v.home[0].info); h >= match && homeEntryClosed(splitPathParts(resolved[len(anc[h].path):])) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	rel, err := filepath.Rel(anc[match].path, resolved)
	if err != nil {
		return BrowsedPath{}, ErrNotBrowsable
	}
	b := BrowsedPath{Root: anc[match].path, Rel: rel, rootInfo: anc[match].info, files: v.statics.files}
	if last := anc[len(anc)-1]; last.path == resolved {
		b.info = last.info
	}
	return b, nil
}

func (v *view) listing(dir string) (ListedDir, error) {
	if b, err := v.browse(dir); err == nil {
		return ListedDir{Dir: b.Abs(), Show: v.showUnder(b.Abs()), rooted: b, inside: true, info: b.info}, nil
	} else if !errors.Is(err, ErrNotBrowsable) {
		return ListedDir{}, err
	}
	resolved, err := v.clean(dir)
	if err != nil {
		return ListedDir{}, err
	}
	anc := v.ancestors(resolved)
	if len(anc) == 0 || anc[len(anc)-1].path != resolved || v.denied(resolved, anc) ||
		!slices.ContainsFunc(v.targetAnc, func(fi os.FileInfo) bool { return os.SameFile(fi, anc[len(anc)-1].info) }) {
		return ListedDir{}, ErrNotBrowsable
	}
	show := func(name string) bool {
		fi := v.stat(filepath.Join(resolved, name))
		if fi == nil {
			return false
		}
		if slices.ContainsFunc(v.targetAnc, func(t os.FileInfo) bool { return os.SameFile(t, fi) }) {
			return true
		}
		_, err := v.browse(filepath.Join(resolved, name))
		return err == nil
	}
	return ListedDir{Dir: resolved, Show: show, info: anc[len(anc)-1].info}, nil
}

// strict reports whether the resolved path lies under a credential dot-directory of home
// (not a session worktree kept below the state directory), where every credential-looking
// name is secret rather than only the ones that are in a project.
func (v *view) strict(real string) bool {
	rest, ok := strings.CutPrefix(real, v.home[0].path+string(filepath.Separator))
	return ok && strings.HasPrefix(rest, ".") && !sessionWorktreeTree(splitPathParts(rest))
}

// sessionWorktreeTree reports whether a path below home (as components) lies in the worktrees
// of sessions kept below the state directory: those are projects, not credential directories.
func sessionWorktreeTree(comps []string) bool {
	if len(comps) < 2 || comps[0] != stateDirName {
		return false
	}
	switch comps[1] {
	case "worktrees":
		return true
	case "workspaces", "instances":
		return len(comps) >= 4 && comps[3] == "worktrees"
	}
	return false
}

// showUnder filters what a listing of dir shows: credential locations and files named
// like secrets stay out of sight wherever the directory is, and so do the closed
// entries directly under home.
func (v *view) showUnder(dir string) func(string) bool {
	strict := v.strict(dir)
	atHome := false
	if fi := v.stat(dir); fi != nil && os.SameFile(fi, v.home[0].info) {
		atHome = true
	}
	return func(name string) bool {
		if atHome && homeEntryClosed([]string{name}) {
			return false
		}
		if credfiles.Secret(name, strict) {
			return false
		}
		fi := v.stat(filepath.Join(dir, name))
		if fi == nil {
			return true
		}
		if sameAsAny(fi, v.creds) {
			return false
		}
		return !v.knownCredentialFile(fi) // a listing hides what is known; opening refuses what could be
	}
}
