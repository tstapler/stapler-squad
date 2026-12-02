//go:build windows

package fsops

import "os"

// ownedByCurrentUser: ownership is not read on Windows, where homes are per user already.
func ownedByCurrentUser(os.FileInfo) bool { return true }

func writableByCurrentUser(string) bool { return true }
