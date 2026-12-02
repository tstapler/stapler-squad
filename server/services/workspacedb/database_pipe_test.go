//go:build !windows

package workspacedb

import (
	"os"
	"path/filepath"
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
