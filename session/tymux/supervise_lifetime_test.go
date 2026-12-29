//go:build !windows

package tymux

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"

	"github.com/tstapler/stapler-squad/envtest"
)

const spawnAndExitHelperEnv = "SSQ_TEST_SPAWN_DAEMON_BINARY"

// Not a test of its own: the "server process" that spawns a daemon and exits.
func TestHelperSpawnDaemonAndExit(t *testing.T) {
	bin := os.Getenv(spawnAndExitHelperEnv)
	if bin == "" {
		t.Skip("helper process only")
	}
	proc, err := startDaemonAttempt(DaemonConfig{Addr: "http://127.0.0.1:19992", BinaryPath: bin})
	require.NoError(t, err)
	fmt.Printf("daemonpid=%d\n", proc.Pid)
}

func TestStartDaemonAttempt_DaemonOutlivesSpawningProcess(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	bin := filepath.Join(dir, "fake-tymuxd")
	alive := filepath.Join(dir, "still-alive")
	script := "#!/bin/sh\nsleep 1\n: > '" + alive + "'\nexec sleep 60\n"
	require.NoError(t, os.WriteFile(bin, []byte(script), 0o700)) //nolint:gosec // test fixture must be executable

	helper := exec.Command(os.Args[0], "-test.run=^TestHelperSpawnDaemonAndExit$", "-test.v") //nolint:norawexec // re-exec of this test binary
	helper.Env = append(os.Environ(), spawnAndExitHelperEnv+"="+bin)
	out, err := helper.Output()
	require.NoError(t, err, "helper output: %s", out)

	_, rest, found := strings.Cut(string(out), "daemonpid=")
	require.True(t, found, "helper output: %s", out)
	pid, err := strconv.Atoi(strings.Fields(rest)[0])
	require.NoError(t, err)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })

	// Written by the daemon after the helper has exited; signal 0 would also succeed on a zombie.
	require.Eventually(t, func() bool { _, err := os.Stat(alive); return err == nil }, 10*time.Second, 50*time.Millisecond,
		"daemon died with the process that spawned it")
	sid, err := unix.Getsid(pid)
	require.NoError(t, err)
	assert.Equal(t, pid, sid, "daemon must lead its own session so terminal and process-group signals miss it")
}
