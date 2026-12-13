//go:build !windows

package fsops

import (
	"fmt"
	"os"
	"syscall"
)

// DupPTYFile duplicates f into an independent *os.File. The dup gets its own
// poll.FD, so setting a read deadline on (or closing) the returned file has
// no effect on f or its other readers — the underlying open file description
// is only released once every fd referencing it is closed.
func DupPTYFile(f *os.File) (*os.File, error) {
	// Not f.Fd(): it switches the shared open file description to blocking mode, and
	// os.NewFile then registers the dup as non-pollable, so SetReadDeadline is ignored.
	rc, err := f.SyscallConn()
	if err != nil {
		return nil, fmt.Errorf("failed to duplicate PTY fd: %w", err)
	}
	dupFd := -1
	var dupErr error
	if ctlErr := rc.Control(func(fd uintptr) { dupFd, dupErr = syscall.Dup(int(fd)) }); ctlErr != nil {
		return nil, fmt.Errorf("failed to duplicate PTY fd: %w", ctlErr)
	}
	if dupErr != nil {
		return nil, fmt.Errorf("failed to duplicate PTY fd: %w", dupErr)
	}
	return os.NewFile(uintptr(dupFd), f.Name()), nil
}
