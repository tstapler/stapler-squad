//go:build !windows

package movebundle

import "syscall"

// noFollow makes an open fail on a symlink at the final name.
const noFollow = syscall.O_NOFOLLOW
