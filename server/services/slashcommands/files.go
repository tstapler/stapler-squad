package slashcommands

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

const (
	// maxHeader bounds how much of a command or skill file is read to find its frontmatter.
	maxHeader = 64 << 10
	// maxJSON bounds the plugin registry, manifest and settings files.
	maxJSON = 4 << 20
)

var errNotRegular = errors.New("not a regular file")

// isRegularFile follows symlinks.
func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// readHead returns at most limit bytes of a regular file. The type is checked
// before opening because opening a FIFO blocks.
func readHead(path string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errNotRegular
	}
	// #nosec G304 -- fixed names or directory listings under the Claude config dir,
	// an installed plugin, or a validated target_directory.
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// insideRoot reports whether path, with symlinks resolved, stays under root. An
// empty root does not restrict.
func insideRoot(root, path string) bool {
	if root == "" {
		return true
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(resolveSymlinks(root), real)
	return err == nil && filepath.IsLocal(rel)
}
