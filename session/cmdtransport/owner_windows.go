//go:build windows

package cmdtransport

import "io/fs"

// unixOwner reports no uid: Windows has no syscall.Stat_t, so ownership vetting is skipped.
func unixOwner(fs.FileInfo) (uint32, bool) { return 0, false }
