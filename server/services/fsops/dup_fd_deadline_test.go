//go:build !windows

package fsops

import (
	"errors"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// StreamTerminal relies on a read deadline on the dup'd PTY file to notice
// cancellation; the dup must therefore stay pollable.
func TestDupPTYFile_should_HonorReadDeadline(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	require.NoError(t, err)
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })

	dup, err := DupPTYFile(r)
	require.NoError(t, err)
	t.Cleanup(func() { _ = dup.Close() })

	require.NoError(t, dup.SetReadDeadline(time.Now().Add(50*time.Millisecond)), "dup is not pollable, so deadlines are silently ignored")
	done := make(chan error, 1)
	go func() {
		_, readErr := dup.Read(make([]byte, 8))
		done <- readErr
	}()
	select {
	case readErr := <-done:
		require.True(t, errors.Is(readErr, os.ErrDeadlineExceeded), "got %v", readErr)
	case <-time.After(3 * time.Second):
		t.Fatal("read ignored its deadline and blocked")
	}
}
