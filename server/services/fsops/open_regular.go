package fsops

import (
	"errors"
	"os"
)

// ErrNotRegular is returned when the file opened turned out not to be a regular file.
var ErrNotRegular = errors.New("not a regular file")

// OpenRegularIn opens name, a plain file name inside dir, for reading. The open
// neither follows a link at name nor waits for a writer, and the file it got is
// checked to be a regular file before anything is read from it. dir is held as
// narrowly as possible: an os.Root on that directory alone.
func OpenRegularIn(dir, name string) (*os.File, os.FileInfo, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	// os.Root follows links inside the root even with O_NOFOLLOW, so the name is
	// looked at first, and the open file must be that very file.
	named, err := root.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, nil, ErrNotRegular
	}
	f, err := root.OpenFile(name, os.O_RDONLY|openReadFlags, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() || !os.SameFile(named, info) {
		_ = f.Close()
		return nil, nil, ErrNotRegular
	}
	return f, info, nil
}
