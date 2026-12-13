package fsops

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// linkFS is the part of the filesystem the link resolver needs.
type linkFS interface {
	Lstat(name string) (os.FileInfo, error)
	Readlink(name string) (string, error)
}

type osLinks struct{}

func (osLinks) Lstat(name string) (os.FileInfo, error) { return os.Lstat(name) }
func (osLinks) Readlink(name string) (string, error)   { return os.Readlink(name) }

// resolveLinks resolves the symlinks in path (absolute) one component at a time, as
// the kernel does: ".." applies to the already resolved prefix, a link's target is
// walked the same way, and more than maxSymlinkHops links is an error. The part of
// path that does not exist is appended unresolved, unless a ".." follows it, which no
// kernel would resolve. It always terminates: each link costs a hop.
func resolveLinks(fsys linkFS, path string) (string, error) {
	volume := filepath.VolumeName(path)
	root := volume + string(filepath.Separator)
	pending := splitPathParts(path[len(volume):])
	resolved := root
	for hops := 0; len(pending) > 0; {
		comp := pending[0]
		pending = pending[1:]
		switch comp {
		case "", ".":
			continue
		case "..":
			resolved = filepath.Dir(resolved)
			continue
		}
		next := filepath.Join(resolved, comp)
		info, err := fsys.Lstat(next)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				if slices.Contains(pending, "..") {
					return "", ErrNotBrowsable
				}
				return filepath.Join(append([]string{next}, pending...)...), nil
			}
			if errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ELOOP) {
				return "", fmt.Errorf("%w: %v", ErrNotBrowsable, err)
			}
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			resolved = next
			continue
		}
		if hops++; hops > maxSymlinkHops {
			return "", ErrNotBrowsable
		}
		target, err := fsys.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			targetVolume := filepath.VolumeName(target)
			resolved = targetVolume + string(filepath.Separator)
			target = target[len(targetVolume):]
		}
		pending = append(splitPathParts(target), pending...)
	}
	return resolved, nil
}

func splitPathParts(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) })
}
