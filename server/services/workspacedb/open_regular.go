package workspacedb

import (
	"errors"
	"os"
)

var errNotRegular = errors.New("not a regular file")

// openRegularFile opens path for reading when it is a regular file, without waiting for a
// writer (a named pipe has none) and without following a link at its name.
func openRegularFile(path string) (*os.File, error) {
	named, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !named.Mode().IsRegular() {
		return nil, errNotRegular
	}
	// #nosec G304 -- path passed resolveUnder in the caller.
	f, err := os.OpenFile(path, os.O_RDONLY|openFlags, 0)
	if err != nil {
		return nil, err
	}
	if opened, statErr := f.Stat(); statErr != nil || !opened.Mode().IsRegular() || !os.SameFile(opened, named) {
		_ = f.Close()
		return nil, errNotRegular
	}
	return f, nil
}
