package fsops

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// ErrNotRegular is returned when the file opened turned out not to be a regular file.
var ErrNotRegular = errors.New("not a regular file")

// ErrChanged is returned when what was opened is not what the policy decided on.
var ErrChanged = fmt.Errorf("%w: it changed while it was opened", ErrNotBrowsable)

// OpenRegularIn opens rel, a path below root, for reading. The final name must not be
// a link and the open must not wait for a writer; the file that was opened is checked
// to be the regular file that the name showed. Links in the path are followed only
// inside root, which refuses any that lead out.
func OpenRegularIn(root *os.Root, rel string) (*os.File, error) {
	return openRegularIn(root, rel, nil)
}

// openRegularIn is OpenRegularIn with a hook between the look at the name and the open (tests).
func openRegularIn(root *os.Root, rel string, between func()) (*os.File, error) {
	// os.Root follows links inside the root even with O_NOFOLLOW, so the name is
	// looked at first, and the open file must be that very file.
	named, err := root.Lstat(rel)
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	if between != nil {
		between()
	}
	f, err := root.OpenFile(rel, os.O_RDONLY|openReadFlags, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(named, info) {
		_ = f.Close()
		return nil, ErrNotRegular
	}
	return f, nil
}

// openWait is how long the first open waits for the credential directories to be read when
// they are not yet known (a server just started); later opens do not wait, and the
// link-count rule applies until they are known.
const openWait = 2 * time.Second

// OpenFile opens the file the policy decided on. The allowed root is opened first and
// must still be the directory that was judged; whatever is then opened below it must be
// the same file that was judged, so a directory swapped for a link after the decision
// is refused rather than read through.
func (b BrowsedPath) OpenFile() (*os.File, os.FileInfo, error) {
	if b.info == nil {
		return nil, nil, os.ErrNotExist
	}
	if !b.info.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	root, err := b.openRoot()
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := OpenRegularIn(root, b.Rel)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, b.info) {
		_ = f.Close()
		return nil, nil, ErrChanged
	}
	// A name made or removed since the decision may have turned this into a credential
	// file under another name; the open file is judged again, by identity.
	if b.files != nil {
		b.files.WaitOnce(openWait) // the first open after a start pays the wait, not every one
	}
	if b.files.HasWithin(info, 0) {
		_ = f.Close()
		return nil, nil, ErrNotBrowsable
	}
	return f, info, nil
}

// IsDir reports whether the path was a directory when the policy decided on it.
func (b BrowsedPath) IsDir() bool { return b.info != nil && b.info.IsDir() }

// openRoot opens the allowed root and checks it is the directory that was judged.
func (b BrowsedPath) openRoot() (*os.Root, error) {
	root, err := os.OpenRoot(b.Root)
	if err != nil {
		return nil, err
	}
	if opened, err := root.Stat("."); err != nil || b.rootInfo == nil || !os.SameFile(opened, b.rootInfo) {
		_ = root.Close()
		return nil, ErrChanged
	}
	return root, nil
}
