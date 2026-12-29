package tymux

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
)

func TestLostSessions(t *testing.T) {
	t.Parallel()
	a, b := SessionRef{ID: "1", Name: "a"}, SessionRef{ID: "2", Name: "b"}
	before := SessionSnapshot{Running: true, DaemonPID: 10, Sessions: []SessionRef{a, b}}
	up := func(pid int, sessions ...SessionRef) SessionSnapshot {
		return SessionSnapshot{Running: true, DaemonPID: pid, Sessions: sessions}
	}

	for name, tc := range map[string]struct {
		after      SessionSnapshot
		want       []SessionRef
		daemonLost bool
	}{
		"all survive":           {up(10, a, b), nil, false},
		"one finished":          {up(10, a), []SessionRef{b}, false},
		"daemon gone":           {SessionSnapshot{}, []SessionRef{a, b}, true},
		"daemon replaced":       {up(11, a, b), []SessionRef{a, b}, true},
		"new pid unrecorded":    {up(0, a, b), nil, false},
		"unknown pid, all gone": {up(0), []SessionRef{a, b}, true},
		"new session appeared":  {up(10, a, b, SessionRef{ID: "3"}), nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lost, daemonLost := LostSessions(before, tc.after)
			assert.Equal(t, tc.want, lost)
			assert.Equal(t, tc.daemonLost, daemonLost)
		})
	}
}

func TestStopOwnedTymuxd_LeavesALiveSiblingsDaemon(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	pidFile := filepath.Join(dir, tymuxdPIDFileName)
	// The parent process stands in for a live sibling server; the pid file must be left alone.
	require.NoError(t, os.WriteFile(pidFile, []byte("999999999"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, tymuxdOwnerFileName), []byte(strconv.Itoa(os.Getppid())), 0o600))

	require.NoError(t, StopOwnedTymuxd(ShutdownStopReason))
	assert.FileExists(t, pidFile)

	// Once this process owns it, the stop proceeds and drops the dead pid's file.
	require.NoError(t, writeTymuxdPIDFile(999999999))
	require.NoError(t, StopOwnedTymuxd(ShutdownStopReason))
	assert.NoFileExists(t, pidFile)
}

func TestTakeSessionSnapshot_NoDaemonIsNotRunning(t *testing.T) {
	dir := envtest.NewIsolatedStateDir(t)
	t.Setenv("TYMUXD_ADDR", "127.0.0.1:1")
	t.Setenv("TYMUXD_SOCKET_PATH", filepath.Join(dir, "absent.sock"))

	snap, err := TakeSessionSnapshot(t.Context())
	require.NoError(t, err)
	assert.False(t, snap.Running)
	assert.Empty(t, snap.Sessions)
}

func TestResolveDaemonAddr_AcceptsTheBareFormPanesInherit(t *testing.T) {
	t.Setenv("TYMUXD_ADDR", "127.0.0.1:7999")
	assert.Equal(t, "http://127.0.0.1:7999", resolveDaemonAddr())
}
