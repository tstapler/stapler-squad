package gitwt

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// fakeBackend answers the two remote lookups Provision makes; every other method panics via
// the nil embedded interface, proving the remote attach path calls nothing else.
type fakeBackend struct {
	backend.Backend
	sha       backend.CommitSHA
	shaErr    error
	branch    backend.BranchName
	branchErr error
	locs      []backend.RepoLocation
}

func (f *fakeBackend) ResolveRef(_ context.Context, loc backend.RepoLocation, _ backend.RefName) (backend.CommitSHA, error) {
	f.locs = append(f.locs, loc)
	return f.sha, f.shaErr
}

func (f *fakeBackend) CurrentBranch(_ context.Context, loc backend.RepoLocation) (backend.BranchName, error) {
	f.locs = append(f.locs, loc)
	return f.branch, f.branchErr
}

func remoteInput(fb *fakeBackend) ProvisionInput {
	return ProvisionInput{
		SessionType:      domain.SessionTypeExistingWorktree,
		Title:            "remote-attach",
		Path:             "/srv/repo",
		ExistingWorktree: "/srv/wt",
		Remote:           true,
		Runner:           tmux.LocalRunner{},
		Backend:          fb,
		Location:         func(p string) backend.RepoLocation { return backend.Remote{Host: "box", Path: backend.RemotePath(p)} },
	}
}

func TestProvision_should_ResolveShaAndBranchFromRemote_When_ExistingWorktreeIsRemote(t *testing.T) {
	t.Parallel()
	fb := &fakeBackend{sha: "0123456789abcdef0123456789abcdef01234567", branch: "feature-x"}

	res, err := Provision(remoteInput(fb))

	require.NoError(t, err)
	require.NotNil(t, res.Worktree)
	assert.Equal(t, "feature-x", res.Branch)
	assert.Equal(t, "feature-x", res.Worktree.GetBranchName())
	assert.Equal(t, "0123456789abcdef0123456789abcdef01234567", res.Worktree.GetBaseCommitSHA())
	assert.Equal(t, "/srv/wt", res.Worktree.GetWorktreePath())
	require.Len(t, fb.locs, 2, "ResolveRef then CurrentBranch")
	for _, loc := range fb.locs {
		assert.Equal(t, "/srv/wt", loc.Dir())
	}
}

func TestProvision_should_KeepExplicitBranchAndSkipBranchLookup_When_RemoteBranchIsSet(t *testing.T) {
	t.Parallel()
	fb := &fakeBackend{sha: "abc", branch: "ignored"}
	in := remoteInput(fb)
	in.Branch = "explicit"

	res, err := Provision(in)

	require.NoError(t, err)
	assert.Equal(t, "explicit", res.Branch)
	require.Len(t, fb.locs, 1, "only ResolveRef; the branch is already known")
}

func TestProvision_should_FallBackToUnknown_When_RemoteLookupsFailOrHeadIsDetached(t *testing.T) {
	t.Parallel()
	cases := map[string]*fakeBackend{
		"detached head":   {sha: "abc", branchErr: backend.ErrDetachedHead},
		"lookup failures": {shaErr: context.DeadlineExceeded, branchErr: context.DeadlineExceeded},
		"empty answers":   {},
	}
	for name, fb := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			res, err := Provision(remoteInput(fb))

			require.NoError(t, err)
			assert.Equal(t, "unknown", res.Branch)
			if fb.sha == "" {
				assert.Equal(t, "unknown", res.Worktree.GetBaseCommitSHA())
			}
		})
	}
}

func TestProvision_should_RequireWorktreePath_When_SessionTypeIsExistingWorktree(t *testing.T) {
	t.Parallel()
	in := remoteInput(&fakeBackend{})
	in.ExistingWorktree = ""

	_, err := Provision(in)

	require.ErrorContains(t, err, "existing worktree path required")
}

func TestProvision_should_RejectRemoteNewWorktree_BeforeAnyDiscovery(t *testing.T) {
	t.Parallel()
	fb := &fakeBackend{}
	in := remoteInput(fb)
	in.SessionType = domain.SessionTypeNewWorktree

	_, err := Provision(in)

	require.ErrorContains(t, err, "remote execution target only supports")
	assert.Empty(t, fb.locs)
}

func TestProvision_should_ReturnNoWorktree_When_SessionIsDirectoryOrNewProjectWithoutBranch(t *testing.T) {
	t.Parallel()
	for _, st := range []domain.SessionType{domain.SessionTypeDirectory, domain.SessionTypeNewProject} {
		t.Run(string(st), func(t *testing.T) {
			t.Parallel()
			in := remoteInput(&fakeBackend{})
			in.SessionType = st
			in.Branch = "ignored-for-remote"

			res, err := Provision(in)

			require.NoError(t, err)
			assert.Nil(t, res.Worktree)
			assert.Empty(t, res.Branch, "a worktree-less session clears the branch")
		})
	}
}

func TestProvision_should_BootstrapRepoAndCreateWorktree_When_LocalNewProjectHasBranch(t *testing.T) {
	t.Parallel()
	target := filepath.Join(t.TempDir(), "fresh")

	res, err := Provision(ProvisionInput{SessionType: domain.SessionTypeNewProject, Title: "fresh", Path: target, Branch: "fresh-branch", Runner: tmux.LocalRunner{}})

	require.NoError(t, err)
	require.NotNil(t, res.Worktree)
	assert.Equal(t, "fresh-branch", res.Branch)
	_, statErr := os.Stat(filepath.Join(target, ".git"))
	require.NoError(t, statErr)
}

func TestProvision_should_CreateMissingDirectory_OnlyWhenCreateIfMissingAndLocal(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name            string
		createIfMissing bool
		remote          bool
		wantCreated     bool
	}{
		{"local create", true, false, true},
		{"local no flag", false, false, false},
		{"remote ignores flag", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			target := filepath.Join(t.TempDir(), "dir")

			res, err := Provision(ProvisionInput{SessionType: domain.SessionTypeDirectory, Title: "d", Path: target, CreateIfMissing: tc.createIfMissing, Remote: tc.remote})

			require.NoError(t, err)
			assert.Nil(t, res.Worktree)
			_, statErr := os.Stat(target)
			assert.Equal(t, tc.wantCreated, statErr == nil)
		})
	}
}

func TestProvision_should_ReturnError_When_SessionTypeIsUnrecognized(t *testing.T) {
	t.Parallel()

	_, err := Provision(ProvisionInput{SessionType: domain.SessionType("bogus"), Title: "x"})

	require.ErrorContains(t, err, "unrecognized session type")
}

// TestEnsureDirectorySessionPath_CreatesAndGitInitsMissingDirectory verifies that
// a not-yet-existing path is created and git-initialized, matching the same
// behavior the inline SessionTypeDirectory/CreateIfMissing branch had before this
// logic was extracted into an exported, reusable function.
func TestEnsureDirectorySessionPath_CreatesAndGitInitsMissingDirectory(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "new-repo")

	err := EnsureDirectorySessionPath(target)
	require.NoError(t, err)

	info, statErr := os.Stat(target)
	require.NoError(t, statErr)
	require.True(t, info.IsDir())

	_, gitErr := os.Stat(filepath.Join(target, ".git"))
	require.NoError(t, gitErr, "expected target to be git-initialized")
}

// TestEnsureDirectorySessionPath_NoopWhenAlreadyExists verifies calling it on an
// already-existing directory (already a git repo, from a prior call) is a no-op
// that doesn't error — this is what makes it safe to call once before spawning a
// session and rely on the spawn's own CreateIfMissing check finding the directory
// already present.
func TestEnsureDirectorySessionPath_NoopWhenAlreadyExists(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "existing-repo")

	require.NoError(t, EnsureDirectorySessionPath(target))
	// Second call on the same, now-existing (and git-initialized) path must also succeed.
	require.NoError(t, EnsureDirectorySessionPath(target))

	_, gitErr := os.Stat(filepath.Join(target, ".git"))
	require.NoError(t, gitErr)
}

// TestEnsureDirectorySessionPath_ReturnsErrorOnNonNotExistStatFailure verifies that
// a stat failure other than "does not exist" (e.g. a path component that isn't a
// directory, producing ENOTDIR) surfaces as an error instead of being silently
// treated as "already exists, no-op" — a real path a plain os.IsNotExist check
// would otherwise mask.
func TestEnsureDirectorySessionPath_ReturnsErrorOnNonNotExistStatFailure(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	fileAsParent := filepath.Join(base, "not-a-dir")
	require.NoError(t, os.WriteFile(fileAsParent, []byte("x"), 0o644))

	// fileAsParent is a file, so treating it as a directory component (target
	// "underneath" it) fails stat with ENOTDIR, not IsNotExist.
	target := filepath.Join(fileAsParent, "child")

	err := EnsureDirectorySessionPath(target)
	require.Error(t, err)
}

// TestEnsureDirectorySessionPath_NoopWhenPathIsAnExistingFile documents the actual
// (pre-existing, unchanged-by-extraction) behavior: the function only acts when
// os.Stat reports the path does not exist at all — an existing plain file is left
// untouched rather than triggering git.InitializeProjectDirectory's own
// file-collision error, because the exists-check short-circuits first. This
// matches the original inline SessionTypeDirectory/CreateIfMissing logic exactly.
func TestEnsureDirectorySessionPath_NoopWhenPathIsAnExistingFile(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "not-a-dir")
	require.NoError(t, os.WriteFile(target, []byte("x"), 0o644))

	require.NoError(t, EnsureDirectorySessionPath(target))

	info, statErr := os.Stat(target)
	require.NoError(t, statErr)
	require.False(t, info.IsDir(), "the existing file must be left untouched, not replaced with a directory")
}

func TestProvision_should_NotClaimTheCreationWarning_When_NoDivergenceWasEvaluated(t *testing.T) {
	t.Parallel()
	remote := remoteInput(&fakeBackend{sha: "abc", branch: "main"})

	res, err := Provision(remote)

	require.NoError(t, err)
	assert.False(t, res.SetsCreationWarning, "a remote attach never evaluates divergence")

	dir := remoteInput(&fakeBackend{})
	dir.SessionType = domain.SessionTypeDirectory
	res, err = Provision(dir)
	require.NoError(t, err)
	assert.False(t, res.SetsCreationWarning, "a directory session never evaluates divergence")
}

// Only new_worktree evaluates divergence from the default branch, so only it may replace a
// warning CreateSession recorded; new_project (with and without a branch) and a local
// existing_worktree attach must not.
func TestProvision_should_SetTheCreationWarningOnlyForNewWorktree(t *testing.T) {
	t.Parallel()
	base := t.TempDir()

	withBranch, err := Provision(ProvisionInput{SessionType: domain.SessionTypeNewProject, Title: "np-branch", Path: filepath.Join(base, "np-branch"), Branch: "np-branch", Runner: tmux.LocalRunner{}})
	require.NoError(t, err)
	assert.False(t, withBranch.SetsCreationWarning, "new_project with a branch")

	noBranch, err := Provision(ProvisionInput{SessionType: domain.SessionTypeNewProject, Title: "np-plain", Path: filepath.Join(base, "np-plain"), Runner: tmux.LocalRunner{}})
	require.NoError(t, err)
	assert.False(t, noBranch.SetsCreationWarning, "new_project without a branch")

	repoDir := filepath.Join(base, "main-repo")
	runGit(t, base, "init", "-q", "-b", "main", repoDir)
	runGit(t, repoDir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	wtDir := filepath.Join(base, "linked")
	runGit(t, repoDir, "worktree", "add", "-q", "-b", "linked-branch", wtDir)
	existing, err := Provision(ProvisionInput{SessionType: domain.SessionTypeExistingWorktree, Title: "linked", Path: repoDir, ExistingWorktree: wtDir, Runner: tmux.LocalRunner{}})
	require.NoError(t, err)
	assert.False(t, existing.SetsCreationWarning, "local existing_worktree")

	repo := filepath.Join(base, "nw")
	_, err = Provision(ProvisionInput{SessionType: domain.SessionTypeNewProject, Title: "nw", Path: repo, Runner: tmux.LocalRunner{}})
	require.NoError(t, err)
	newWT, err := Provision(ProvisionInput{SessionType: domain.SessionTypeNewWorktree, Title: "nw", Path: repo, Branch: "nw-branch", Runner: tmux.LocalRunner{}})
	require.NoError(t, err)
	assert.True(t, newWT.SetsCreationWarning, "new_worktree")
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "git %v: %s", args, out)
}
