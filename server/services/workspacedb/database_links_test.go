package workspacedb

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// linkInBaseDir creates <home>/.stapler-squad/<unique> pointing at target.
func linkInBaseDir(t *testing.T, target string) string {
	t.Helper()
	home, err := os.UserHomeDir() // TestMain installs a temp HOME
	require.NoError(t, err)
	baseDir := filepath.Join(home, ".stapler-squad")
	require.NoError(t, os.MkdirAll(baseDir, 0o750))
	link := filepath.Join(baseDir, "link-"+filepath.Base(filepath.Dir(t.TempDir())))
	require.NoError(t, os.Symlink(target, link))
	t.Cleanup(func() { _ = os.Remove(link) })
	return link
}

func mergeCode(dir string) connect.Code {
	_, err := NewDatabaseService().MergeDatabase(context.Background(),
		connect.NewRequest(&sessionv1.MergeDatabaseRequest{ConfigDir: dir}))
	return connect.CodeOf(err)
}

func TestDatabaseRPCs_ShouldJudgeAWorkspaceByWhereItResolves(t *testing.T) {
	t.Parallel()
	assert.Equal(t, connect.CodeInvalidArgument, mergeCode(linkInBaseDir(t, t.TempDir())), "merge, directory elsewhere")
}

func TestSwitchDatabase_ShouldRejectADanglingWorkspaceLink(t *testing.T) {
	t.Parallel()
	// The target never exists, so an accepted request answers NotFound and restarts nothing.
	link := linkInBaseDir(t, filepath.Join(t.TempDir(), "missing"))
	_, err := NewDatabaseService().SwitchDatabase(context.Background(),
		connect.NewRequest(&sessionv1.SwitchDatabaseRequest{ConfigDir: link}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "%v", err)
}

func TestMergeDatabase_ShouldJudgeTheSourceFileByWhereItResolves(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	source := filepath.Join(home, ".stapler-squad", "workspaces", "ws-with-linked-db")
	require.NoError(t, os.MkdirAll(source, 0o750))
	t.Cleanup(func() { _ = os.RemoveAll(source) })
	elsewhere := filepath.Join(t.TempDir(), "other.db")
	require.NoError(t, os.WriteFile(elsewhere, nil, 0o600))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(source, "sessions.db")))

	assert.Equal(t, connect.CodeInvalidArgument, mergeCode(source))
}

// Serial: it switches HOME to a directory of its own.
func TestSwitchDatabase_ShouldStoreWhereTheWorkspaceReallyIs(t *testing.T) {
	home := svctest.WithFakeHome(t)
	baseDir := filepath.Join(home, ".stapler-squad")
	real := filepath.Join(baseDir, "workspaces", "switch-real")
	require.NoError(t, os.MkdirAll(real, 0o750))
	link := filepath.Join(baseDir, "switch-link")
	require.NoError(t, os.Symlink(real, link))
	svc := &DatabaseService{restart: func() {}}

	_, err := svc.SwitchDatabase(context.Background(), connect.NewRequest(&sessionv1.SwitchDatabaseRequest{ConfigDir: link}))

	require.NoError(t, err)
	stored, err := os.ReadFile(filepath.Join(baseDir, "preferred_workspace"))
	require.NoError(t, err)
	assert.Equal(t, real, string(stored))
}

func TestFileMatchesPath_ShouldNoticeASwappedFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "sessions.db")
	require.NoError(t, os.WriteFile(path, []byte("a"), 0o600))
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	assert.True(t, fileMatchesPath(f, path))

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.WriteFile(path, []byte("b"), 0o600))
	assert.False(t, fileMatchesPath(f, path))
}

// Only the places a workspace's state lives can be switched to or merged from; other
// directories under the base directory (session worktrees) cannot.
func TestDatabaseRPCs_ShouldAcceptOnlyWorkspaceDirectories(t *testing.T) {
	home := svctest.WithFakeHome(t)
	baseDir := filepath.Join(home, ".stapler-squad")
	worktree := filepath.Join(baseDir, "worktrees", "session-1")
	require.NoError(t, os.MkdirAll(worktree, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "sessions.db"), nil, 0o600))
	svc := &DatabaseService{restart: func() {}}

	_, err := svc.SwitchDatabase(context.Background(), connect.NewRequest(&sessionv1.SwitchDatabaseRequest{ConfigDir: worktree}))
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err), "switch, session worktree")
	assert.Equal(t, connect.CodeInvalidArgument, mergeCode(worktree), "merge, session worktree")

	for _, ok := range []string{"workspaces/w1", "instances/i1"} {
		dir := filepath.Join(baseDir, filepath.FromSlash(ok))
		require.NoError(t, os.MkdirAll(dir, 0o750))
		_, err := svc.SwitchDatabase(context.Background(), connect.NewRequest(&sessionv1.SwitchDatabaseRequest{ConfigDir: dir}))
		assert.NoError(t, err, ok)
	}
}
