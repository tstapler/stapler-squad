//go:build !windows

package fsops

import (
	"os"
	"syscall"
)

// ownedByCurrentUser reports whether the file belongs to this process's user.
func ownedByCurrentUser(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}

// writableByCurrentUser reports whether this process's user may write to path: the
// mount of a disk the user owns reports another owner on file systems without Unix
// ownership (NTFS, exFAT, SMB), but still lets the user write.
func writableByCurrentUser(path string) bool {
	return syscall.Access(path, 2) == nil // 2 is W_OK
}
