//go:build !windows

package gitwiring

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// git push runs git-remote-https and a credential helper as children; killing only the git
// process left them running after the move was cancelled.
func TestGitRunner_should_KillGrandchildren_When_ContextCancelled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	// Only the grandchild keeps this FIFO open for writing, so EOF means it exited. kill(pid, 0)
	// cannot tell: a zombie still answers until whichever subreaper adopted it calls wait.
	alive := filepath.Join(dir, "alive")
	require.NoError(t, syscall.Mkfifo(alive, 0o600))
	fd, err := syscall.Open(alive, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Close(fd) })
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := gitRunner{}.Run(ctx, "", "sh", "-c", `exec 3>"$2"; sleep 300 & exec 3>&-; echo $! > "$1"; wait`, "sh", pidFile, alive)
		done <- err
	}()

	var pid int
	require.Eventually(t, func() bool {
		raw, err := os.ReadFile(pidFile)
		if err != nil {
			return false
		}
		p, err := strconv.Atoi(strings.TrimSpace(string(raw)))
		pid = p
		return err == nil && p > 0
	}, 10*time.Second, 10*time.Millisecond)
	t.Cleanup(func() {
		if t.Failed() { // never signal a pid the test saw die: it may have been reused
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	})

	// EAGAIN, not EOF: the grandchild holds the FIFO, so the EOF below is about it.
	_, err = syscall.Read(fd, make([]byte, 1))
	require.ErrorIs(t, err, syscall.EAGAIN)

	cancel()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	require.Eventually(t, func() bool {
		n, err := syscall.Read(fd, make([]byte, 1))
		return n == 0 && err == nil
	},
		10*time.Second, 20*time.Millisecond, "grandchild %d survived cancellation", pid)
}
