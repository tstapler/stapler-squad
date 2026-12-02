//go:build !windows

package workspacedb

import "syscall"

const openFlags = syscall.O_NONBLOCK | syscall.O_NOFOLLOW
