//go:build !windows

package credfiles

import (
	"os"
	"syscall"
)

type fileID struct{ dev, ino uint64 }

// idSet holds file identities as device and inode numbers.
type idSet struct{ m map[fileID]struct{} }

func idOf(info os.FileInfo) (fileID, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return fileID{}, false
	}
	return fileID{uint64(st.Dev), uint64(st.Ino)}, true //nolint:unconvert // widths differ by platform
}

func (s *idSet) add(info os.FileInfo) {
	if id, ok := idOf(info); ok {
		if s.m == nil {
			s.m = map[fileID]struct{}{}
		}
		s.m[id] = struct{}{}
	}
}

func (s *idSet) has(info os.FileInfo) bool {
	id, ok := idOf(info)
	if !ok {
		return false
	}
	_, found := s.m[id]
	return found
}

// multiplyLinked reports whether the file has more than one name.
func multiplyLinked(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return !ok || st.Nlink > 1
}

// deviceOf returns the device the file lives on.
func deviceOf(info os.FileInfo) (uint64, bool) {
	id, ok := idOf(info)
	return id.dev, ok
}
