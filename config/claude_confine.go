package config

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

var (
	errDangling = errors.New("link leads nowhere")
	errChanged  = fmt.Errorf("%w: the file changed while it was opened", ErrInvalidConfig)
)

// editTarget is a file the editor may read or write, resolved and judged once, and then
// addressed as a path below the root it was judged in. The path is walked with links
// refused, both to take the judged identity and to use the file, and what is opened must
// be what was judged, so swapping in a link at any moment cannot redirect the editor.
type editTarget struct {
	// anchor is the resolved directory, root or above it, from which no link is followed;
	// "" for a file not there yet, whose claudeDir may itself be a link.
	anchor   string
	root     string
	rootInfo os.FileInfo // nil for claudeDir itself, which may not exist yet
	rel      string
	info     os.FileInfo // nil when the file does not exist yet
	viaLink  bool
	// sensitive judges the file that was opened: a name made or removed between the
	// judging and the open can turn what looked like an ordinary file into a credential
	// file, so the open file is looked at again, by identity.
	sensitive func(os.FileInfo) bool
	// walkKnown says whether the credential files are known, so that sensitive is exact;
	// when they are not, the open file is also checked to keep one name around the open.
	walkKnown func() bool
	// between is called between the checks around an open (tests).
	between func(step int)
}

// resolveTarget resolves filename to one of the files ListConfigs offers: a non-hidden
// regular file directly in claudeDir. A link may lead elsewhere (dotfile managers), but
// only to a place confinement allows, and not to a hidden or credential-named file nor to
// any sensitive file (claudeDir's hidden files, ~/.claude.json, ~/.ssh and the like).
func (m *ClaudeConfigManager) resolveTarget(filename string) (string, editTarget, error) {
	if filename != filepath.Base(filename) || strings.HasPrefix(filename, ".") {
		return "", editTarget{}, fmt.Errorf("%w: %q is not an editable config file", ErrInvalidConfig, filename)
	}
	path, err := resolveConfigPath(m.claudeDir, filename)
	if err != nil {
		return "", editTarget{}, fmt.Errorf("%w: %w", ErrInvalidConfig, err)
	}
	named, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		created := editTarget{root: m.claudeDir, rel: filename}
		if dir, err := os.Stat(m.claudeDir); err == nil {
			created.rootInfo = dir
		}
		return path, created, nil
	}
	if err != nil {
		return "", editTarget{}, fmt.Errorf("failed to stat config file: %w", err)
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path, editTarget{}, errDangling
	}
	if strings.HasPrefix(filepath.Base(target), ".") || credfiles.Secret(filepath.Base(target), true) {
		return "", editTarget{}, fmt.Errorf("%w: %q links to a hidden or credential-named file", ErrInvalidConfig, filename)
	}
	found, ok := m.confinement(target)
	if !ok {
		return "", editTarget{}, fmt.Errorf("%w: %q leads to a place the editor does not use", ErrInvalidConfig, filename)
	}
	if m.resolved != nil {
		m.resolved()
	}
	switch err := found.identify(); {
	case errors.Is(err, os.ErrNotExist):
		return path, editTarget{}, errDangling
	case err != nil:
		return "", editTarget{}, fmt.Errorf("failed to stat config file: %w", err)
	case !found.info.Mode().IsRegular():
		return "", editTarget{}, fmt.Errorf("%w: %q is not a regular file", ErrInvalidConfig, filename)
	case m.isSensitiveFile(found.info, target):
		return "", editTarget{}, fmt.Errorf("%w: %q is another name for a sensitive file", ErrInvalidConfig, filename)
	}
	found.viaLink = named.Mode()&os.ModeSymlink != 0
	found.sensitive, found.walkKnown = m.isSensitiveInfo, m.credentialsKnown
	return path, found, nil
}

// identify records which directory is root and which file is at rel, following no link, so
// that the identity belongs to the path that was judged by name and not to what a link put
// there since leads to.
func (t *editTarget) identify() error {
	root, err := t.openRoot()
	if err != nil {
		return err
	}
	rootInfo, err := root.Stat(".")
	if err != nil {
		_ = root.Close()
		return err
	}
	dir, err := descend(root, filepath.Dir(t.rel))
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	info, err := dir.Lstat(filepath.Base(t.rel))
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errChanged
	}
	t.rootInfo, t.info = rootInfo, info
	return nil
}

// confinement says in which root target (resolved) lies and where below it: claudeDir
// (directly in it, and not hidden), or a dotfiles root that really lies inside the home
// directory (not in a credential location laid out as in home, nor under a neverWritten
// directory). One rule for both directions, so what a link may lead to when saved is also
// what it may lead to when read.
func (m *ClaudeConfigManager) confinement(target string) (editTarget, bool) {
	if hasNeverWritten(target) {
		return editTarget{}, false
	}
	if claude, err := filepath.EvalSymlinks(m.claudeDir); err == nil {
		if rel, inside := relWithin(claude, target); inside {
			if strings.ContainsRune(rel, filepath.Separator) || strings.HasPrefix(rel, ".") {
				return editTarget{}, false
			}
			return editTarget{anchor: m.claudeAnchor(claude), root: claude, rel: rel}, filepath.Join(claude, rel) == target
		}
	}
	if m.home == "" {
		return editTarget{}, false
	}
	realHome, err := filepath.EvalSymlinks(m.home)
	if err != nil {
		return editTarget{}, false
	}
	for _, r := range dotfilesRoots() {
		dir, err := filepath.EvalSymlinks(filepath.Join(m.home, filepath.FromSlash(r)))
		if err != nil {
			continue
		}
		if _, inside := relWithin(realHome, dir); !inside { // a root that leads out of home is no root
			continue
		}
		if rel, inside := relWithin(dir, target); inside && !hasNeverWritten(rel) && !credfiles.InCredentialPath(rel, ".claude") {
			// the path that is walked must be the one that was judged by name
			return editTarget{anchor: realHome, root: dir, rel: rel}, filepath.Join(dir, rel) == target
		}
	}
	return editTarget{}, false
}

// claudeAnchor is where the walk to claude (claudeDir, resolved) starts: the home it lies
// in, so that no directory between them can be swapped for a link, or itself when it lies
// elsewhere.
func (m *ClaudeConfigManager) claudeAnchor(claude string) string {
	if m.home == "" {
		return claude
	}
	realHome, err := filepath.EvalSymlinks(m.home)
	if err != nil {
		return claude
	}
	if _, inside := relWithin(realHome, claude); !inside {
		return claude
	}
	return realHome
}

func (t editTarget) openRoot() (*os.Root, error) {
	root, err := t.openConfiningDir()
	if err != nil || t.rootInfo == nil {
		return root, err
	}
	return mustBe(root, t.rootInfo)
}

func (t editTarget) openConfiningDir() (*os.Root, error) {
	if t.anchor == "" {
		return os.OpenRoot(t.root)
	}
	below, err := filepath.Rel(t.anchor, t.root)
	if err != nil || !filepath.IsLocal(below) {
		return nil, errChanged
	}
	named, err := os.Lstat(t.anchor)
	if err != nil {
		return nil, err
	}
	anchor, err := os.OpenRoot(t.anchor)
	if err != nil {
		return nil, err
	}
	if anchor, err = mustBe(anchor, named); err != nil {
		return nil, err
	}
	return descend(anchor, below)
}

// openParent opens the directory the file is in, and names the file in it.
func (t editTarget) openParent() (*os.Root, string, error) {
	root, err := t.openRoot()
	if err != nil {
		return nil, "", err
	}
	dir, err := descend(root, filepath.Dir(t.rel))
	return dir, filepath.Base(t.rel), err
}

// descend opens rel below dir one name at a time, following no link. It takes over dir.
func descend(dir *os.Root, rel string) (*os.Root, error) {
	if rel == "." {
		return dir, nil
	}
	for _, name := range strings.Split(rel, string(filepath.Separator)) {
		child, err := openChild(dir, name)
		_ = dir.Close()
		if err != nil {
			return nil, err
		}
		dir = child
	}
	return dir, nil
}

// openChild opens the directory that name itself is. os.Root follows a link below it, so
// what was opened must be what was looked at.
func openChild(dir *os.Root, name string) (*os.Root, error) {
	named, err := dir.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !named.IsDir() {
		return nil, errChanged
	}
	child, err := dir.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	return mustBe(child, named)
}

// mustBe returns dir if it is the directory want describes, and closes it if not.
func mustBe(dir *os.Root, want os.FileInfo) (*os.Root, error) {
	if now, err := dir.Stat("."); err != nil || !os.SameFile(now, want) {
		_ = dir.Close()
		return nil, errChanged
	}
	return dir, nil
}

// read returns the content of the file that was judged, from the open file.
func (t editTarget) read() ([]byte, os.FileInfo, error) {
	dir, name, err := t.openParent()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = dir.Close() }()
	// os.Root follows a link at the last name itself, whatever the open flags say, so the
	// name is looked at first, and the identity check below catches a link made after that.
	// The flags only keep the open from waiting on a pipe.
	if named, err := dir.Lstat(name); err != nil || named.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errChanged
	}
	t.step(0)
	f, err := dir.OpenFile(name, os.O_RDONLY|noFollowFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	opened, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !opened.Mode().IsRegular() || (t.info != nil && !os.SameFile(opened, t.info)) {
		return nil, nil, errChanged
	}
	if t.sensitive != nil && t.sensitive(opened) {
		return nil, nil, fmt.Errorf("%w: it is another name for a sensitive file", ErrInvalidConfig)
	}
	if t.walkKnown != nil && !t.walkKnown() && !t.keepsOneName(f, dir, opened) {
		return nil, nil, fmt.Errorf("%w: it is another name for a sensitive file", ErrInvalidConfig)
	}
	data, err := io.ReadAll(f)
	return data, opened, err
}

// keepsOneName is the check for a file judged without the credential files being known: it has
// one name, that name is this file, and it still has one name afterwards. A name made or removed
// between the checks shows up in one of them.
func (t editTarget) keepsOneName(f *os.File, dir *os.Root, first os.FileInfo) bool {
	if !credfiles.SingleName(first) {
		return false
	}
	t.step(1)
	named, err := dir.Lstat(filepath.Base(t.rel))
	if err != nil || !os.SameFile(named, first) {
		return false
	}
	t.step(2)
	again, err := f.Stat()
	return err == nil && os.SameFile(again, first) && credfiles.SingleName(again)
}

func (t editTarget) step(n int) {
	if t.between != nil {
		t.between(n)
	}
}

// write replaces the file that was judged (or creates it) with data, in its directory.
// Saving renames a new file over the name, so it never writes into whatever the name led to.
// The check that the name still is the judged file and the rename are two steps: a name
// swapped between them is replaced as a name, in the directory already open.
func (t editTarget) write(data []byte, mode os.FileMode) error {
	dir, name, err := t.openParent()
	if err != nil {
		return err
	}
	defer func() { _ = dir.Close() }()
	if t.info != nil {
		if now, err := dir.Lstat(name); err != nil || !os.SameFile(now, t.info) {
			return errChanged
		}
	}
	t.step(0)
	return replaceIn(dir, name, data, mode)
}

// replaceIn writes data to a fresh temporary file below root and renames it onto rel, so
// whatever was at rel (a link included) is replaced, never written into.
func replaceIn(root *os.Root, rel string, data []byte, mode os.FileMode) (err error) {
	tmp := filepath.Join(filepath.Dir(rel), "."+filepath.Base(rel)+"."+rand.Text()+".tmp")
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("failed to create temporary file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = root.Remove(tmp)
		}
	}()
	_, writeErr := f.Write(data)
	if err := errors.Join(writeErr, f.Chmod(mode), f.Close()); err != nil {
		return fmt.Errorf("failed to write temporary file: %w", err)
	}
	return root.Rename(tmp, rel)
}
