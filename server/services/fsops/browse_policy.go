package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// ErrNotBrowsable is returned for a host path outside the areas the UI may browse.
var ErrNotBrowsable = errors.New("path is outside the browsable directories")

// stateDirName is the application's state directory under home.
const stateDirName = ".stapler-squad"

// homeCredentialPaths are home-relative locations that are never browsable.
var homeCredentialPaths = []string{
	".ssh", ".gnupg", ".aws", ".azure", ".kube", ".docker", ".netrc", ".git-credentials",
	".npmrc", ".pypirc", ".password-store", ".claude.json", ".claude/.credentials.json",
	".config/gcloud", ".config/gh", ".config/op", ".config/1Password",
	".local/share/keyrings", "Library/Keychains",
}

// BrowsePolicy decides which host paths the file browser and path pickers may
// reach: the home directory (minus credential locations and application state)
// plus Roots. Symlinks are resolved before the decision. The zero value allows
// the home directory only.
type BrowsePolicy struct {
	// Home overrides os.UserHomeDir.
	Home string
	// Roots returns further allowed directories (session workspaces, attachments).
	// A root that contains home or application state is ignored.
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

type browseAreas struct {
	home, rawHome string
	roots         []string
	private       []string
}

func (p BrowsePolicy) areas() (browseAreas, error) {
	home := p.Home
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			return browseAreas{}, err
		}
		home = h
	}
	a := browseAreas{rawHome: filepath.Clean(home)}
	var err error
	if a.home, err = resolveExisting(a.rawHome); err != nil {
		return browseAreas{}, err
	}
	for _, d := range append([]string{filepath.Join(a.home, stateDirName)}, p.PrivateDirs...) {
		if real, err := resolveExisting(filepath.Clean(d)); err == nil && filepath.IsAbs(real) {
			a.private = append(a.private, real)
		}
	}
	if p.Roots == nil {
		return a, nil
	}
	for _, r := range p.Roots() {
		if !filepath.IsAbs(r) {
			continue
		}
		real, err := resolveExisting(filepath.Clean(r))
		if err != nil || withinDir(real, a.home) || containsAny(real, a.private) {
			continue
		}
		a.roots = append(a.roots, real)
	}
	return a, nil
}

// Resolve returns where path really is, or ErrNotBrowsable. path may not exist yet.
func (p BrowsePolicy) Resolve(path string) (BrowsedPath, error) {
	a, err := p.areas()
	if err != nil {
		return BrowsedPath{}, err
	}
	return a.resolve(path)
}

func (a browseAreas) resolve(path string) (BrowsedPath, error) {
	clean := filepath.Clean(path)
	if !filepath.IsAbs(clean) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	real, err := resolveExisting(clean)
	if err != nil {
		return BrowsedPath{}, err
	}
	if a.isCredential(clean) || a.isCredential(real) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	for _, root := range a.roots {
		if withinDir(root, real) {
			return browsedUnder(root, real)
		}
	}
	if !withinDir(a.home, real) {
		return BrowsedPath{}, ErrNotBrowsable
	}
	for _, d := range a.private {
		if withinDirFold(d, real) {
			return BrowsedPath{}, ErrNotBrowsable
		}
	}
	return browsedUnder(a.home, real)
}

func browsedUnder(root, real string) (BrowsedPath, error) {
	rel, err := filepath.Rel(root, real)
	if err != nil {
		return BrowsedPath{}, ErrNotBrowsable
	}
	return BrowsedPath{Root: root, Rel: rel}, nil
}

func (a browseAreas) isCredential(path string) bool {
	for _, c := range homeCredentialPaths {
		for _, home := range []string{a.home, a.rawHome} {
			entry := filepath.Join(home, filepath.FromSlash(c))
			if withinDirFold(entry, path) {
				return true
			}
			if real, err := resolveExisting(entry); err == nil && withinDirFold(real, path) {
				return true
			}
		}
	}
	return false
}

// Listing returns where to read dir from and which entry names may be shown.
// A directory that only leads to an allowed area shows just the entries on the way there.
func (p BrowsePolicy) Listing(dir string) (real string, show func(name string) bool, err error) {
	a, err := p.areas()
	if err != nil {
		return "", nil, err
	}
	if b, err := a.resolve(dir); err == nil {
		return b.Abs(), func(string) bool { return true }, nil
	}
	real, err = resolveExisting(filepath.Clean(dir))
	if err != nil {
		return "", nil, err
	}
	targets := append([]string{a.home}, a.roots...)
	if a.isCredential(real) || !containsAny(real, targets) {
		return "", nil, ErrNotBrowsable
	}
	return real, func(name string) bool {
		child := filepath.Join(real, name)
		if containsAny(child, targets) {
			return true
		}
		_, err := a.resolve(child)
		return err == nil
	}, nil
}

// resolveExisting resolves symlinks in the longest existing prefix of path.
func resolveExisting(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	parent := filepath.Dir(path)
	if parent == path || (!errors.Is(err, os.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR)) {
		return "", err
	}
	realParent, err := resolveExisting(parent)
	if err != nil {
		return "", err
	}
	leaf := filepath.Join(realParent, filepath.Base(path))
	// A dangling link is judged by where it points, not by where it sits.
	if target, err := os.Readlink(leaf); err == nil {
		if !filepath.IsAbs(target) {
			target = filepath.Join(realParent, target)
		}
		return resolveExisting(filepath.Clean(target))
	}
	return leaf, nil
}

// withinDir reports whether path is dir or below it.
func withinDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// withinDirFold is withinDir for refusals, so a case-insensitive volume cannot rename past them.
func withinDirFold(dir, path string) bool {
	return withinDir(strings.ToLower(dir), strings.ToLower(path))
}

// containsAny reports whether dir is, or is an ancestor of, any of paths.
func containsAny(dir string, paths []string) bool {
	for _, p := range paths {
		if withinDir(dir, p) {
			return true
		}
	}
	return false
}
