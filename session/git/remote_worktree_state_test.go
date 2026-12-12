package git

// A restored remote worktree must be inspected, diffed and torn down on its own host. The test
// sshd runs real commands against the local filesystem, so these cases check the effects on disk
// and, through spyRunner, that every step went through the remote runner. A local stat or go-git
// call would reach the same files here but never touches the runner.

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/tmux"
)

type spyRunner struct {
	tmux.CommandRunner
	mu   sync.Mutex
	cmds []string
}

func (s *spyRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	s.mu.Lock()
	s.cmds = append(s.cmds, name+" "+strings.Join(args, " "))
	s.mu.Unlock()
	return s.CommandRunner.Run(ctx, dir, name, args...)
}

func (s *spyRunner) Start(ctx context.Context, dir, name string, args ...string) (io.WriteCloser, io.ReadCloser, func() error, error) {
	return s.CommandRunner.Start(ctx, dir, name, args...)
}

func (s *spyRunner) ran(sub string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.cmds {
		if strings.Contains(c, sub) {
			return true
		}
	}
	return false
}

type remoteWT struct {
	gw       *GitWorktree
	spy      *spyRunner
	repo, wt string
	branch   string
}

func newRemoteWT(t *testing.T) *remoteWT {
	t.Helper()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	require.NoError(t, os.MkdirAll(filepath.Join(root, "wts"), 0o755))
	initTestBareRepo(t, repo, "main")
	spy := &spyRunner{CommandRunner: newTestSSHRunner(t, startTestSSHServer(t))}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	const branch = "session/remote-1"
	_, err := spy.CommandRunner.Run(ctx, repo, "git", "branch", branch)
	require.NoError(t, err)
	wtPath := filepath.Join(root, "wts", "remote-1")
	require.NoError(t, NewRemoteWorktreeOps(spy.CommandRunner).CreateWorktree(ctx, RemoteWorktree{RepoPath: repo, WorktreePath: wtPath, Branch: branch}))
	sha, err := spy.CommandRunner.Run(ctx, repo, "git", "rev-parse", "HEAD")
	require.NoError(t, err)
	gw := NewGitWorktreeFromStorage(repo, wtPath, "remote-1", branch, strings.TrimSpace(string(sha)), WithCommandRunner(spy))
	require.NotNil(t, gw)
	return &remoteWT{gw: gw, spy: spy, repo: repo, wt: gw.GetWorktreePath(), branch: branch}
}

func TestGitWorktree_DirExists_should_AskTheRunner_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)

	exists, err := r.gw.DirExists()
	require.NoError(t, err)
	assert.True(t, exists)
	assert.True(t, r.spy.ran("test -d "+r.wt), "existence must be checked through the runner")

	require.NoError(t, os.RemoveAll(r.wt))
	exists, err = r.gw.DirExists()
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestGitWorktree_IsDirtyUncached_should_SeeRemoteChanges_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)

	clean, err := r.gw.IsDirtyUncached()
	require.NoError(t, err)
	require.False(t, clean)
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "README.md"), []byte("edited\n"), 0o644))

	dirty, err := r.gw.IsDirtyUncached()

	require.NoError(t, err)
	assert.True(t, dirty, "uncommitted remote work must read as dirty so teardown refuses to delete it")
	assert.True(t, r.spy.ran("status"), "dirtiness must be computed by the remote git")
}

func TestGitWorktree_Diff_should_CountRemoteChanges_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "README.md"), []byte("test repo\nline two\nline three\n"), 0o644))

	stats := r.gw.Diff()

	require.NoError(t, stats.Error)
	assert.Equal(t, 2, stats.Added)
	assert.Contains(t, stats.Content, "+line two")
	assert.True(t, r.spy.ran("diff"))
}

// remoteGit runs git in the remote worktree through the runner, failing the test on error.
func (r *remoteWT) remoteGit(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := r.spy.CommandRunner.Run(ctx, r.wt, "git", args...)
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func TestGitWorktree_CommitForRemoval_should_CommitOnTheRemoteHost_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	r.remoteGit(t, "config", "user.name", "Remote Tester")
	r.remoteGit(t, "config", "user.email", "remote@example.invalid")
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "README.md"), []byte("edited\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "fresh.txt"), []byte("new\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, ".backlog-context.md"), []byte("scaffolding\n"), 0o644))

	require.NoError(t, r.gw.CommitForRemoval("save work"))

	assert.Equal(t, "save work", r.remoteGit(t, "log", "-1", "--format=%s"))
	assert.Equal(t, "fresh.txt\nREADME.md", strings.Join(sortedLines(r.remoteGit(t, "show", "--name-only", "--format=", "HEAD")), "\n"),
		"the commit carries the user's files and not the scaffolding")
	assert.Equal(t, "?? .backlog-context.md", r.remoteGit(t, "status", "--porcelain"), "only scaffolding is left, uncommitted")
	assert.True(t, r.spy.ran("commit"), "the commit must run on the remote host")
}

func TestGitWorktree_CommitForRemoval_should_RefuseRemoteSubmodules_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	r.remoteGit(t, "config", "user.name", "Remote Tester")
	r.remoteGit(t, "config", "user.email", "remote@example.invalid")
	head := r.remoteGit(t, "rev-parse", "HEAD")
	r.remoteGit(t, "update-index", "--add", "--cacheinfo", "160000,"+head+",vendored")

	err := r.gw.CommitForRemoval("save work")

	require.Error(t, err)
	assert.ErrorIs(t, err, ErrUncommittedAfterCommit, "removal must be refused when submodules cannot be verified remotely")
	assert.Contains(t, err.Error(), "submodule")
}

func sortedLines(s string) []string {
	lines := strings.Split(s, "\n")
	slices.SortFunc(lines, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return lines
}

func TestGitWorktree_Diff_should_CountRemoteUntrackedFiles_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "fresh.txt"), []byte("one\ntwo\nthree\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, ".gitignore"), []byte("ignored.log\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "ignored.log"), []byte("noise\n"), 0o644))

	stats := r.gw.Diff()

	require.NoError(t, stats.Error)
	assert.Equal(t, 4, stats.Added, "3 lines of fresh.txt plus 1 of .gitignore; the ignored file is not counted")
	assert.Contains(t, stats.Content, "+++ b/fresh.txt")
	assert.Contains(t, stats.Content, "+two")
	assert.NotContains(t, stats.Content, "noise")
}

// cancelOnRead cancels the diff's context at the first file read, as a poll deadline would.
type cancelOnRead struct {
	tmux.CommandRunner
	cancel context.CancelFunc
}

func (c *cancelOnRead) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	if name == "head" {
		c.cancel()
	}
	return c.CommandRunner.Run(ctx, dir, name, args...)
}

func TestGitWorktree_addRemoteUntracked_should_ReturnContextError_When_DeadlineCutsTheFileReads(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "fresh.txt"), []byte("one\n"), 0o644))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gw := NewGitWorktreeFromStorage(r.repo, r.wt, "remote-1", r.branch, "sha", WithCommandRunner(&cancelOnRead{CommandRunner: r.spy, cancel: cancel}))
	require.NotNil(t, gw)

	err := gw.addRemoteUntracked(ctx, gw.locate(r.wt), &DiffStats{})

	require.ErrorIs(t, err, context.Canceled, "a partial untracked diff must not look complete")
}

// recordCalls notes the longest deadline seen on a git call and whether the settings file was read
// with a size cap.
type recordCalls struct {
	tmux.CommandRunner
	mu            sync.Mutex
	longestGit    time.Duration
	catUnbounded  bool
	settingsReads int
}

func (c *recordCalls) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	c.mu.Lock()
	if dl, ok := ctx.Deadline(); ok && (name == "git" || name == "env") { // the backend runs remote git as `env ... git`
		c.longestGit = max(c.longestGit, time.Until(dl))
	}
	if len(args) > 0 && strings.HasSuffix(args[len(args)-1], injectedSettingsFile) {
		c.settingsReads++
		c.catUnbounded = name != "head"
	}
	c.mu.Unlock()
	return c.CommandRunner.Run(ctx, dir, name, args...)
}

func TestGitWorktree_CommitForRemoval_should_GiveTheCommitChainMoreThanOneOpTimeoutAndCapSettingsReads_When_Remote(t *testing.T) {
	t.Parallel()
	r := newRemoteWT(t)
	r.remoteGit(t, "config", "user.name", "Remote Tester")
	r.remoteGit(t, "config", "user.email", "remote@example.invalid")
	require.NoError(t, os.MkdirAll(filepath.Join(r.wt, ".claude"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, injectedSettingsFile), []byte("{}\n"), 0o644))
	// A host-wide excludes file may ignore the settings file, which would skip the read under test.
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, ".gitignore"), []byte("!"+injectedSettingsFile+"\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(r.wt, "fresh.txt"), []byte("new\n"), 0o644))
	rec := &recordCalls{CommandRunner: r.spy}
	gw := NewGitWorktreeFromStorage(r.repo, r.wt, "remote-1", r.branch, "sha", WithCommandRunner(rec))
	require.NotNil(t, gw)

	_ = gw.CommitForRemoval("save work")

	assert.Greater(t, rec.longestGit, remoteWorktreeOpTimeout, "stage, commit and verify share one deadline that must exceed a single op's")
	require.Positive(t, rec.settingsReads, "the injected settings file must have been read")
	assert.False(t, rec.catUnbounded, "the settings file must be read through a size cap, not an unbounded cat")
}
