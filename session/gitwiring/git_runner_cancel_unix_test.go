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
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := gitRunner{}.Run(ctx, "", "sh", "-c", `sleep 300 & echo $! > "$1"; wait`, "sh", pidFile)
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

	cancel()
	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
	require.Eventually(t, func() bool { return processDead(pid) },
		10*time.Second, 20*time.Millisecond, "grandchild %d survived cancellation", pid)
}

// processDead also accepts a zombie: an orphan is reaped by whichever subreaper adopts it, on its own schedule.
func processDead(pid int) bool {
	if syscall.Kill(pid, 0) == syscall.ESRCH {
		return true
	}
	stat, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat") // absent on darwin
	return err == nil && strings.Contains(string(stat), ") Z ")
}
