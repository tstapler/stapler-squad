package ptyio

import (
	"os"
	"time"
)

// WaitReadable blocks for at most timeout until f has data or has hung up, and
// reports whether a Read would now return without blocking. Unlike
// SetReadDeadline it works on a PTY master the runtime considers blocking
// (creack/pty flips it with File.Fd), so a reader loop can re-check
// cancellation between waits. On platforms without poll(2) it reports ready.
func WaitReadable(f *os.File, timeout time.Duration) (bool, error) {
	return waitReadable(f, timeout)
}
