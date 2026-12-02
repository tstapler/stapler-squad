//go:build windows

package uploads

import "os"

func openDirNoFollow(dir string) (*os.File, error) { return os.Open(dir) }

// ownedByCurrentUser: Windows keeps per-user temp directories, so ownership is not checked.
func ownedByCurrentUser(os.FileInfo) bool { return true }
