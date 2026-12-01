//go:build !windows

package fsops

import "syscall"

// openReadFlags: refuse a link at the final name, and do not block opening a FIFO.
const openReadFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

// openDirFlags opens a directory only, without following a link at its name.
const openDirFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK | syscall.O_DIRECTORY
