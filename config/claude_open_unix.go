//go:build !windows

package config

import "syscall"

// noFollowFlags refuse a link at the final name and do not wait for a writer.
const noFollowFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
