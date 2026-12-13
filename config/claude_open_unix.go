//go:build !windows

package config

import "syscall"

// noFollowFlags do not wait for a writer. (os.Root follows a link at the last name
// itself, so refusing links is done by looking at the name first.)
const noFollowFlags = syscall.O_NOFOLLOW | syscall.O_NONBLOCK
