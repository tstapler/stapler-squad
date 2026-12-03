//go:build !windows

package uploads

import (
	"os"
	"syscall"
)

// openDirNoFollow opens dir for inspection; a link at the final name is refused.
func openDirNoFollow(dir string) (*os.File, error) {
	return os.OpenFile(dir, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
}

// ownedByCurrentUser reports whether the file belongs to this process's user.
func ownedByCurrentUser(info os.FileInfo) bool {
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
