package movetranscript

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// SidecarCaps bound the optional per-conversation directory carried with a transcript.
type SidecarCaps struct {
	MaxFiles int
	MaxBytes int64
	MaxDepth int
}

// DefaultSidecarCaps are the v1 caps.
func DefaultSidecarCaps() SidecarCaps {
	return SidecarCaps{MaxFiles: 64, MaxBytes: 64 << 20, MaxDepth: 4}
}

// SidecarFile is one file of the sidecar directory, named relative to it with '/'.
type SidecarFile struct {
	Name string
	Size int64
}

// ValidateSidecarName accepts clean, local, forward-slash relative names only.
func ValidateSidecarName(name string, maxDepth int) error {
	switch {
	case name == "" || strings.ContainsAny(name, "\\\x00"):
		return fmt.Errorf("%w: %q", ErrBadSidecarName, name)
	case !filepath.IsLocal(name) || path.Clean(name) != name || strings.HasPrefix(name, "/"):
		return fmt.Errorf("%w: %q", ErrBadSidecarName, name)
	case strings.Count(name, "/") >= maxDepth:
		return fmt.Errorf("%w: %q too deep", ErrBadSidecarName, name)
	}
	return nil
}

// CollectSidecar lists the regular files under the conversation's sidecar directory
// without following symlinks. A missing directory yields no files. Anything that is
// not a regular file or directory, and anything over the caps, is an error.
func (l Layout) CollectSidecar(worktree, id string, caps SidecarCaps) ([]SidecarFile, error) {
	dir, err := l.SidecarDir(worktree, id)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var files []SidecarFile
	var total int64
	walkErr := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		rel, relErr := filepath.Rel(dir, p)
		if relErr != nil {
			return relErr
		}
		name := filepath.ToSlash(rel)
		if d.IsDir() {
			return ValidateSidecarName(name, caps.MaxDepth+1)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: %q is not a regular file", ErrBadSidecarName, name)
		}
		if err := ValidateSidecarName(name, caps.MaxDepth); err != nil {
			return err
		}
		total += info.Size()
		if len(files) >= caps.MaxFiles || total > caps.MaxBytes {
			return ErrSidecarTooLarge
		}
		files = append(files, SidecarFile{Name: name, Size: info.Size()})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return files, nil
}

// OpenSidecar opens one collected file for streaming into a bundle.
func (l Layout) OpenSidecar(worktree, id, name string) (io.ReadCloser, error) {
	dir, err := l.SidecarDir(worktree, id)
	if err != nil {
		return nil, err
	}
	if err := ValidateSidecarName(name, 64); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("movetranscript: open sidecar dir: %w", err)
	}
	f, err := root.Open(filepath.FromSlash(name))
	_ = root.Close()
	if err != nil {
		return nil, fmt.Errorf("movetranscript: open sidecar file: %w", err)
	}
	return f, nil
}

// PlaceSidecarFile writes one sidecar file under the target's sidecar directory,
// creating parents at 0700 and the file at 0600 with O_EXCL|O_NOFOLLOW.
func (l Layout) PlaceSidecarFile(worktree, id, name string, src io.Reader, caps SidecarCaps) error {
	if err := ValidateSidecarName(name, caps.MaxDepth); err != nil {
		return err
	}
	dir, err := l.SidecarDir(worktree, id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return fmt.Errorf("movetranscript: create sidecar dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("movetranscript: open sidecar dir: %w", err)
	}
	defer root.Close()
	rel := filepath.FromSlash(name)
	if parent := filepath.Dir(rel); parent != "." {
		if err := root.MkdirAll(parent, dirPerm); err != nil {
			return fmt.Errorf("%w: %v", ErrBadSidecarName, err)
		}
	}
	f, err := root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, filePerm)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadSidecarName, err)
	}
	if _, err := io.Copy(f, io.LimitReader(src, caps.MaxBytes+1)); err != nil {
		f.Close()
		return fmt.Errorf("movetranscript: write sidecar file: %w", err)
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return fmt.Errorf("movetranscript: fsync sidecar file: %w", err)
	}
	return f.Close()
}
