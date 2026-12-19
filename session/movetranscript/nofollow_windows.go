//go:build windows

package movetranscript

// noFollow is 0: Windows has no O_NOFOLLOW. O_EXCL on create already refuses an
// existing entry (including a symlink) and os.Root refuses links that escape the root.
const noFollow = 0
