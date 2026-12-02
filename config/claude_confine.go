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
// addressed as a path below the root it was judged in. Opening goes through that root
// (which must still be the directory that was judged) with links refused, and the file
// that is opened must be the one that was judged, so swapping a link between the check
// and the use cannot redirect the editor.
type editTarget struct {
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
	info, err := os.Stat(target)
	if err != nil {
		return path, editTarget{}, errDangling
	}
	switch {
	case !info.Mode().IsRegular():
		return "", editTarget{}, fmt.Errorf("%w: %q is not a regular file", ErrInvalidConfig, filename)
	case strings.HasPrefix(filepath.Base(target), ".") || credfiles.Secret(filepath.Base(target), true):
		return "", editTarget{}, fmt.Errorf("%w: %q links to a hidden or credential-named file", ErrInvalidConfig, filename)
	}
	root, rel, ok := m.confinement(target)
	if !ok {
		return "", editTarget{}, fmt.Errorf("%w: %q leads to a place the editor does not use", ErrInvalidConfig, filename)
	}
	if m.isSensitiveFile(info, target) {
		return "", editTarget{}, fmt.Errorf("%w: %q is another name for a sensitive file", ErrInvalidConfig, filename)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", editTarget{}, fmt.Errorf("%w: %q leads to a place the editor does not use", ErrInvalidConfig, filename)
	}
	return path, editTarget{
		root: root, rootInfo: rootInfo, rel: rel, info: info, viaLink: named.Mode()&os.ModeSymlink != 0,
		sensitive: m.isSensitiveInfo, walkKnown: m.credentialsKnown,
	}, nil
}

// confinement says in which root target (resolved) lies and where below it: claudeDir
// (directly in it, and not hidden), or a dotfiles root that really lies inside the home
// directory (not in a credential location laid out as in home, nor under a neverWritten
// directory). One rule for both directions, so what a link may lead to when saved is also
// what it may lead to when read.
func (m *ClaudeConfigManager) confinement(target string) (root, rel string, ok bool) {
	if hasNeverWritten(target) {
		return "", "", false
	}
	if claude, err := filepath.EvalSymlinks(m.claudeDir); err == nil {
		if rel, inside := relWithin(claude, target); inside {
			if strings.ContainsRune(rel, filepath.Separator) || strings.HasPrefix(rel, ".") {
				return "", "", false
			}
			return claude, rel, true
		}
	}
	if m.home == "" {
		return "", "", false
	}
	realHome, err := filepath.EvalSymlinks(m.home)
	if err != nil {
		return "", "", false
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
			return dir, rel, true
		}
	}
	return "", "", false
}

func (t editTarget) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(t.root)
	if err != nil {
		return nil, err
	}
	if t.rootInfo == nil {
		return root, nil
	}
	if now, err := root.Stat("."); err != nil || !os.SameFile(now, t.rootInfo) {
		_ = root.Close()
		return nil, errChanged
	}
	return root, nil
}

// read returns the content of the file that was judged, from the open file.
func (t editTarget) read() ([]byte, os.FileInfo, error) {
	root, err := t.openRoot()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	// os.Root follows a link at the last name itself, whatever the open flags say, so the
	// name is looked at first; the flags only keep the open from waiting on a pipe.
	if named, err := root.Lstat(t.rel); err != nil || named.Mode()&os.ModeSymlink != 0 {
		return nil, nil, errChanged
	}
	f, err := root.OpenFile(t.rel, os.O_RDONLY|noFollowFlags, 0)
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
	if t.walkKnown != nil && !t.walkKnown() && !t.keepsOneName(f, root, opened) {
		return nil, nil, fmt.Errorf("%w: it is another name for a sensitive file", ErrInvalidConfig)
	}
	data, err := io.ReadAll(f)
	return data, opened, err
}

// keepsOneName is the check for a file judged without the credential files being known: it has
// one name, that name is this file, and it still has one name afterwards. A name made or removed
// between the checks shows up in one of them.
func (t editTarget) keepsOneName(f *os.File, root *os.Root, first os.FileInfo) bool {
	if !credfiles.SingleName(first) {
		return false
	}
	t.step(1)
	named, err := root.Lstat(t.rel)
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

// write replaces the file that was judged (or creates it) with data, through its root.
// Saving renames a new file over the name, so it never writes into whatever the name led to.
// The check that the name still is the judged file and the rename are two steps: a name
// swapped between them is replaced as a name, inside the confining root, which only
// affects that root.
func (t editTarget) write(data []byte, mode os.FileMode) error {
	root, err := t.openRoot()
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if t.info != nil {
		if now, err := root.Lstat(t.rel); err != nil || !os.SameFile(now, t.info) {
			return errChanged
		}
	}
	return replaceIn(root, t.rel, data, mode)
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
