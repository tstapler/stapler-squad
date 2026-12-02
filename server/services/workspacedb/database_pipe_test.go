//go:build !windows

package workspacedb

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// The source database is read as a file, never waited on, and must itself sit in a workspace directory.
func TestMergeDatabase_ShouldNotWaitOnAPipeAndShouldNotTakeADatabaseFromAWorktree(t *testing.T) {
	home := svctest.WithFakeHome(t)
	baseDir := filepath.Join(home, ".stapler-squad")
	piped := filepath.Join(baseDir, "workspaces", "piped")
	require.NoError(t, os.MkdirAll(piped, 0o750))
	require.NoError(t, syscall.Mkfifo(filepath.Join(piped, "sessions.db"), 0o600))
	worktree := filepath.Join(baseDir, "worktrees", "s1")
	require.NoError(t, os.MkdirAll(worktree, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "sessions.db"), nil, 0o600))
	linked := filepath.Join(baseDir, "workspaces", "linked")
	require.NoError(t, os.MkdirAll(linked, 0o750))
	require.NoError(t, os.Symlink(filepath.Join(worktree, "sessions.db"), filepath.Join(linked, "sessions.db")))

	codes := make(chan [2]connect.Code, 1)
	go func() { codes <- [2]connect.Code{mergeCode(piped), mergeCode(linked)} }()
	select {
	case got := <-codes:
		assert.Equal(t, connect.CodeInvalidArgument, got[0], "named pipe")
		assert.Equal(t, connect.CodeInvalidArgument, got[1], "database inside a session worktree")
	case <-time.After(5 * time.Second):
		t.Fatal("the merge waited on the pipe")
	}
}

// A database name flipped between a regular file and a named pipe, after the check and before
// the open, never makes the open wait.
func TestOpenRegularFile_ShouldNeverWaitOnAPipeSwappedInAfterTheCheck(t *testing.T) {
	t.Parallel()
	name := filepath.Join(t.TempDir(), "sessions.db")
	require.NoError(t, os.WriteFile(name, []byte("x"), 0o600))
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			if os.Remove(name) == nil && syscall.Mkfifo(name, 0o600) == nil {
				_ = os.Remove(name)
			}
			_ = os.WriteFile(name, []byte("x"), 0o600)
		}
	}()
	defer func() { stop.Store(true); <-done }()

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := 0; i < 3000; i++ {
			if f, err := openRegularFile(name); err == nil {
				info, statErr := f.Stat()
				assert.NoError(t, statErr)
				assert.True(t, info.Mode().IsRegular(), "a pipe was returned")
				_ = f.Close()
			}
		}
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("an open waited on a pipe")
	}
}
