//go:build !windows

package cmdtransport

import (
	"io/fs"
	"syscall"
)

func unixOwner(info fs.FileInfo) (uint32, bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}
