package instance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/fixturetest"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/repopath"

	"github.com/tstapler/stapler-squad/session/domain"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/git"
)

// runGitOutput is runGit's (backlog_review_test.go) sibling for callers that
// need the command's stdout, e.g. rev-parse.
func runGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoErrorf(t, err, "git %v failed: %s", args, out)
	return string(out)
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

// TestSetupFirstTimeWorktree_NewWorktree_AlwaysFailsOnMissingPath documents
// SessionTypeNewWorktree's deliberately strict, unconditional contract: it
// requires an existing repo and never bootstraps one, regardless of
// CreateIfMissing (there is no bootstrap-supporting branch in this case at
// all) — the exact bug 9037ed5e0 fixed for CreateBacklogWorktree. A genuinely
// new project that also wants an isolated worktree must go through
// SessionTypeNewProject with a branch set instead (see
// TestSetupFirstTimeWorktree_NewProject_CreatesWorktree_When_BranchSet).
func TestSetupFirstTimeWorktree_NewWorktree_AlwaysFailsOnMissingPath(t *testing.T) {
	t.Parallel()

	for _, createIfMissing := range []bool{false, true} {
		t.Run(fmt.Sprintf("CreateIfMissing=%v", createIfMissing), func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			target := filepath.Join(base, "gone-repo")

			inst, err := NewInstance(InstanceOptions{
				Title:           "missing-repo",
				Path:            target,
				Program:         "claude",
				SessionType:     domain.SessionTypeNewWorktree,
				CreateIfMissing: createIfMissing,
			})
			require.NoError(t, err)

			err = inst.setupFirstTimeWorktree()
			require.Error(t, err)
			require.False(t, inst.gitManager.HasWorktree())
		})
	}
}

// TestSetupFirstTimeWorktree_NewWorktree_BranchesFromOriginDefault_NotAmbientHEAD
// reproduces this bug's exact report: the source repo's ambient checked-out
// HEAD is a divergent, unrelated in-progress branch, and the new_worktree
// session must still branch from origin's default branch tip, not that
// ambient HEAD — with the divergence surfaced via Instance.CreationWarning
// rather than silently proceeding.
func TestSetupFirstTimeWorktree_NewWorktree_BranchesFromOriginDefault_NotAmbientHEAD(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	sessiontest.RunGit(t, origin, "init", "-b", "main")
	sessiontest.RunGit(t, origin, "config", "user.email", "test@localhost")
	sessiontest.RunGit(t, origin, "config", "user.name", "Test")
	require.NoError(t, os.WriteFile(filepath.Join(origin, "README.md"), []byte("origin\n"), 0o644))
	sessiontest.RunGit(t, origin, "add", "README.md")
	sessiontest.RunGit(t, origin, "commit", "-m", "initial commit")
	mainSHA := strings.TrimSpace(runGitOutput(t, origin, "rev-parse", "main"))

	work := t.TempDir()
	sessiontest.RunGit(t, work, "clone", origin, ".")
	sessiontest.RunGit(t, work, "checkout", "-b", "unrelated-in-progress-work")
	require.NoError(t, os.WriteFile(filepath.Join(work, "unrelated.txt"), []byte("unrelated\n"), 0o644))
	sessiontest.RunGit(t, work, "add", "unrelated.txt")
	sessiontest.RunGit(t, work, "commit", "-m", "unrelated in-progress commit")

	inst, err := NewInstance(InstanceOptions{
		Title:       "divergence-check",
		Path:        work,
		Program:     "claude",
		SessionType: domain.SessionTypeNewWorktree,
	})
	require.NoError(t, err)

	require.NoError(t, inst.setupFirstTimeWorktree())

	require.True(t, inst.gitManager.HasWorktree())
	// setupFirstTimeWorktree only records the resolved GitWorktree (the actual
	// `git worktree add` runs later, during the instance's Start() lifecycle) —
	// so assert on the recorded base commit rather than disk state.
	require.Equal(t, mainSHA, inst.gitManager.GetWorktree().GetBaseCommitSHA(),
		"new worktree must branch from origin's default branch, not the ambient checked-out divergent branch")
	require.NotEmpty(t, inst.GetCreationWarning(), "ambient HEAD divergence must surface a warning, not silent success")
}

// TestSetupFirstTimeWorktree_NewWorktree_NoWarning_When_AmbientHEADMatchesBase
// verifies the common case — a source repo already checked out on its
// default branch — produces no spurious divergence warning.
func TestSetupFirstTimeWorktree_NewWorktree_NoWarning_When_AmbientHEADMatchesBase(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	sessiontest.RunGit(t, origin, "init", "-b", "main")
	sessiontest.RunGit(t, origin, "config", "user.email", "test@localhost")
	sessiontest.RunGit(t, origin, "config", "user.name", "Test")
	require.NoError(t, os.WriteFile(filepath.Join(origin, "README.md"), []byte("origin\n"), 0o644))
	sessiontest.RunGit(t, origin, "add", "README.md")
	sessiontest.RunGit(t, origin, "commit", "-m", "initial commit")

	work := t.TempDir()
	sessiontest.RunGit(t, work, "clone", origin, ".")

	inst, err := NewInstance(InstanceOptions{
		Title:       "no-divergence-check",
		Path:        work,
		Program:     "claude",
		SessionType: domain.SessionTypeNewWorktree,
	})
	require.NoError(t, err)

	require.NoError(t, inst.setupFirstTimeWorktree())

	require.True(t, inst.gitManager.HasWorktree())
	require.Empty(t, inst.GetCreationWarning(), "no divergence expected when ambient HEAD already matches the resolved base")
}

// TestSetupFirstTimeWorktree_NewProject_CreatesWorktree_When_BranchSet covers
// the "steam-controls" regression (found 2026-09-05): the web-app's "New
// Project, opened as New Worktree" flow targets a path that never exists yet
// by construction, and now routes through SessionTypeNewProject (which always
// bootstraps) with an explicit branch, rather than SessionTypeNewWorktree
// (which never bootstraps — see the test above). Before this fix, that flow
// incorrectly submitted SessionTypeNewWorktree against the nonexistent path
// and always failed with "repository path does not exist".
func TestSetupFirstTimeWorktree_NewProject_CreatesWorktree_When_BranchSet(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "brand-new-project")

	inst, err := NewInstance(InstanceOptions{
		Title:       "steam-controls",
		Path:        target,
		Program:     "claude",
		SessionType: domain.SessionTypeNewProject,
		Branch:      "steam-controls",
	})
	require.NoError(t, err)

	require.NoError(t, inst.setupFirstTimeWorktree())

	_, gitErr := os.Stat(filepath.Join(target, ".git"))
	require.NoError(t, gitErr, "expected the missing project path to be git-initialized")
	require.True(t, inst.gitManager.HasWorktree(), "expected a worktree to be created off the bootstrapped repo")
	require.NotEqual(t, target, inst.gitManager.GetWorktreePath(), "worktree must live in a separate directory from the main repo, matching an existing repo's NewWorktree behavior")
}

// TestSetupFirstTimeWorktree_NewProject_NoWorktree_When_BranchEmpty documents
// the unchanged "open as directory" behavior: SessionTypeNewProject with no
// branch set still just bootstraps the repo with no worktree, exactly as
// before this case gained worktree-creation support.
func TestSetupFirstTimeWorktree_NewProject_NoWorktree_When_BranchEmpty(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "brand-new-directory-project")

	inst, err := NewInstance(InstanceOptions{
		Title:       "new-directory-project",
		Path:        target,
		Program:     "claude",
		SessionType: domain.SessionTypeNewProject,
	})
	require.NoError(t, err)

	require.NoError(t, inst.setupFirstTimeWorktree())

	_, gitErr := os.Stat(filepath.Join(target, ".git"))
	require.NoError(t, gitErr, "expected the missing project path to be git-initialized")
	require.False(t, inst.gitManager.HasWorktree(), "expected no worktree when no branch was requested")
}

// TestSetupFirstTimeWorktree_should_ReturnError_When_SessionTypeUnrecognized
// is worktree-envvars-hijack Task 4.3.1b: an Instance with an off-nominal
// SessionType (anything outside the switch's five known constants) must fail
// loudly instead of the pre-Story-3.2.1 behavior of silently sharing the
// SessionTypeDirectory no-op arm. Constructed as a raw struct literal (not
// NewInstance, which already rejects an invalid SessionType via
// SessionType.IsValid() before setupFirstTimeWorktree is ever reached) so
// this test exercises setupFirstTimeWorktree's own default: arm directly.
func TestSetupFirstTimeWorktree_should_ReturnError_When_SessionTypeUnrecognized(t *testing.T) {
	t.Parallel()
	inst := &Instance{
		Title:       "bogus-session-type",
		Path:        t.TempDir(),
		SessionType: domain.SessionType("bogus"),
	}

	err := inst.setupFirstTimeWorktree()

	require.Error(t, err)
	require.Contains(t, err.Error(), "bogus")
}

// TestSetupFirstTimeWorktree_should_PublishUpdatedSnapshot_When_SessionTypeDirectory
// is worktree-envvars-hijack Story 3.2.2: every setupFirstTimeWorktree case --
// not just SessionTypeNewWorktree, which already republished inline -- must
// publish its i.Branch mutation through the lock-guarded snapshot so a
// lock-free Snapshot() read never observes a stale pre-call value. Run under
// go test -race per this repo's instance-lock-free-reads.md rule.
func TestSetupFirstTimeWorktree_should_PublishUpdatedSnapshot_When_SessionTypeDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	inst, err := NewInstance(InstanceOptions{
		Title:       "snapshot-republish-directory",
		Path:        dir,
		Program:     "claude",
		SessionType: domain.SessionTypeDirectory,
	})
	require.NoError(t, err)

	// Seed a non-empty Branch directly under i.mu, republishing so the
	// baseline snapshot carries it -- lets the assertion below distinguish a
	// stale, pre-call snapshot from the SessionTypeDirectory case's own
	// clear-Branch-to-empty write, correctly republished.
	inst.mu.Lock()
	inst.Branch = "stale-pre-call-branch"
	staleSnap := BuildSnapshot(inst)
	inst.mu.Unlock()
	inst.snapshot.Store(staleSnap)
	require.Equal(t, "stale-pre-call-branch", inst.Snapshot().Branch)

	require.NoError(t, inst.setupFirstTimeWorktree())

	// Read Snapshot() from a separate goroutine, immediately after
	// setupFirstTimeWorktree() returns, to exercise the lock-free
	// atomic.Pointer read/write pair under -race rather than just a
	// same-goroutine sequential read.
	got := make(chan string, 1)
	go func() {
		got <- inst.Snapshot().Branch
	}()
	require.Equal(t, "", <-got, "concurrent Snapshot() must observe the post-mutation Branch, never the stale pre-call value")
}

// TestGetEffectiveRootDir_ReturnsWorktreePath_EvenWhenMissingFromDisk documents
// that GetEffectiveRootDir must stay disk-existence-agnostic: HistoryLinker
// correlates sessions by the nominal worktree path string (see
// TestHistoryLinker_CorrelateSession_UsesWorktreePath_NotBasePath in
// history_linker_test.go), which requires the raw path regardless of whether
// the directory is actually present on disk.
func TestGetEffectiveRootDir_ReturnsWorktreePath_EvenWhenMissingFromDisk(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "nonexistent-worktree")

	inst := &Instance{Title: "worktree-session", Path: repoPath, Status: domain.Active}
	inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, worktreePath))

	require.Equal(t, worktreePath, inst.GetEffectiveRootDir())
}

// TestWorkspace_FallsBackToRepoRoot_WhenWorktreePathMissingFromDisk is a
// regression test for the "directory not found: ." ListFiles bug: a worktree
// removed from disk (e.g. by pause_session, which preserves the branch but
// deletes the worktree directory) left GetEffectiveRootDir's stale path
// flowing straight into filesystem-reading callers like FileService.ListFiles.
// Workspace() must fall back to RepoRoot when the worktree path no longer
// exists, while GetEffectiveRootDir itself stays unchanged (see the test
// above) for HistoryLinker's path-string correlation use case.
func TestWorkspace_FallsBackToRepoRoot_WhenWorktreePathMissingFromDisk(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "nonexistent-worktree")

	inst := &Instance{Title: "worktree-session", Path: repoPath, Status: domain.Active}
	inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, worktreePath))

	ws := inst.Workspace()
	require.Equal(t, repoPath, ws.ExistingDir, "must fall back to RepoRoot when the worktree path is gone")
	require.Equal(t, repoPath, ws.RepoRoot)
}

// TestWorkspace_UsesWorktreePath_WhenPresentOnDisk verifies Workspace() does
// NOT fall back when the worktree path genuinely exists — the fallback must
// be a real disk-existence check, not an unconditional preference for RepoRoot.
func TestWorkspace_UsesWorktreePath_WhenPresentOnDisk(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	// NewGitWorktreeFromStorage canonicalizes worktreePath (via
	// git.CanonicalizeWorktreePath) whenever the directory exists on disk, so
	// the expectation must be canonicalized too -- otherwise this flakes on
	// macOS, where t.TempDir() returns a /var path that's actually a symlink
	// to /private/var (see #558).
	worktreePath := git.CanonicalizeWorktreePath(t.TempDir())

	inst := &Instance{Title: "worktree-session", Path: repoPath, Status: domain.Active}
	inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, worktreePath))

	// NewGitWorktreeFromStorage canonicalizes worktreePath via
	// CanonicalizeWorktreePath since the directory exists on disk (e.g. macOS's
	// /var -> /private/var), so the expected value must go through the same
	// resolution rather than comparing against the raw t.TempDir() string.
	resolvedWorktreePath, err := filepath.EvalSymlinks(worktreePath)
	require.NoError(t, err)

	ws := inst.Workspace()
	require.Equal(t, resolvedWorktreePath, ws.ExistingDir)
	require.Equal(t, repoPath, ws.RepoRoot)
}

// TestWorkspace_ActiveDirAndExistingDir_Diverge_WhenWorktreeMissing is the
// regression test for the WorkspacePeersPanel false-collision bug: two sessions
// in separate worktrees of one repo, both worktrees since cleaned up, must stay
// distinguishable. ExistingDir collapses them onto the shared repo root (it has
// to — that is the only directory left to read from), so ActiveDir is what
// callers comparing two sessions have to use.
func TestWorkspace_ActiveDirAndExistingDir_Diverge_WhenWorktreeMissing(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	goneWorktrees := t.TempDir()

	newSession := func(name string) domain.Workspace {
		inst := &Instance{Title: name, Path: repoPath, Status: domain.Active}
		inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, filepath.Join(goneWorktrees, name)))
		return inst.Workspace()
	}
	first, second := newSession("alpha"), newSession("beta")

	require.Equal(t, first.ExistingDir, second.ExistingDir,
		"ExistingDir is lossy here by design — both fall back to the shared repo root")
	require.NotEqual(t, first.ActiveDir, second.ActiveDir,
		"ActiveDir must keep the sessions distinguishable, which is why comparisons use it")
}

// TestWorkspace_ActiveDir_KeepsWorktreeDir_WhenMissingFromDisk pins ActiveDir as
// disk-agnostic. HistoryLinker correlates on this string and must get the
// nominal worktree path whether or not the directory is still there.
func TestWorkspace_ActiveDir_KeepsWorktreeDir_WhenMissingFromDisk(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()
	worktreePath := filepath.Join(t.TempDir(), "nonexistent-worktree")

	inst := &Instance{Title: "worktree-session", Path: repoPath, Status: domain.Active}
	inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, worktreePath))

	ws := inst.Workspace()
	require.Equal(t, worktreePath, ws.ActiveDir)
	require.Equal(t, worktreePath, ws.WorktreeDir)
	require.Equal(t, repoPath, ws.ExistingDir, "ExistingDir alone falls back")
}

// TestWorkspace_NoWorktree_CollapsesToRepoRoot covers the directory-session
// shape: no worktree, so three of the four fields are the repo root and
// WorktreeDir is empty rather than a duplicate of it.
func TestWorkspace_NoWorktree_CollapsesToRepoRoot(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()

	ws := (&Instance{Title: "directory-session", Path: repoPath, Status: domain.Active}).Workspace()

	require.Equal(t, repoPath, ws.RepoRoot)
	require.Equal(t, repoPath, ws.ActiveDir)
	require.Equal(t, repoPath, ws.ExistingDir)
	require.Empty(t, ws.WorktreeDir)
}

// TestGetWorkingDirectory_MatchesGetEffectiveRootDir_WhenWorktreePathEmpty pins
// the one behaviour this refactor deliberately changed. A worktree set with an
// empty path made GetWorkingDirectory return "" while GetEffectiveRootDir
// returned the repo root; both now answer with the repo root, since every
// caller (cmd.Dir, session start) wants a usable directory.
func TestGetWorkingDirectory_MatchesGetEffectiveRootDir_WhenWorktreePathEmpty(t *testing.T) {
	t.Parallel()
	repoPath := t.TempDir()

	inst := &Instance{Title: "empty-worktree-path", Path: repoPath, Status: domain.Active}
	inst.gitManager.SetWorktree(fixturetest.NewTestGitWorktree(repoPath, ""))

	require.Equal(t, repoPath, inst.GetWorkingDirectory())
	require.Equal(t, inst.GetEffectiveRootDir(), inst.GetWorkingDirectory())
}

// TestGetEffectiveRootDir_ConcurrentWithSetGitHubResolution_NoRace is a
// deterministic regression test (synchronization-hook based, not
// time.Sleep) for the data race backlog item 10fc3913 reported: the
// background resolution pipeline's SetGitHubResolution write (routed
// through the actor, under i.mu) raced DeleteSession's cleanup-path reads
// of GetEffectiveRootDir/Workspace/GetWorkingDirectory, which read the raw
// i.Path field with no synchronization at all.
//
// This exercises the same shape without the full CreateSession/DeleteSession
// RPC machinery: a live actor goroutine (NewLiveInstance) races
// SetGitHubResolution against tight reader loops on the caller's own
// goroutine, gated by a start channel so both sides begin at the same
// instant instead of relying on OS scheduling luck across a single call --
// go test -race -count=100 against this test's own single run already
// found the pre-fix code failed unreliably (see PR description for the
// before/after `go test -race` evidence), so this loops each side many
// times to make detection deterministic rather than probabilistic.
func TestGetEffectiveRootDir_ConcurrentWithSetGitHubResolution_NoRace(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "race-regression", Path: "/tmp/initial-path", Status: domain.Creating}
	li := NewLiveInstance(inst)
	defer li.Stop()

	const iterations = 500
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		<-start
		for n := 0; n < iterations; n++ {
			inst.SetGitHubResolution(domain.GitHubResolution{
				Path:   fmt.Sprintf("/tmp/resolved-%d", n),
				Branch: "resolved-branch",
				Owner:  "octocat",
				Repo:   "Hello-World",
			})
		}
	}()

	go func() {
		defer wg.Done()
		<-start
		for n := 0; n < iterations; n++ {
			_ = inst.GetEffectiveRootDir()
			_ = inst.Workspace()
			_ = inst.GetWorkingDirectory()
		}
	}()

	close(start)
	wg.Wait()
}

// TestApplyWorktreeDetectionLocked_ConcurrentWithSetGitHubResolution_NoRace
// regression-tests applyWorktreeDetectionLocked's write/write race fix
// against setGitHubResolutionLocked. Drives the Locked helper directly via
// sendSyncErr, not the full DetectAndPopulateWorktreeInfo, to exclude that
// method's separate, still-unfixed i.Path read (see its doc comment).
func TestApplyWorktreeDetectionLocked_ConcurrentWithSetGitHubResolution_NoRace(t *testing.T) {
	t.Parallel()
	inst := &Instance{Title: "worktree-detect-write-race", Status: domain.Creating}
	li := NewLiveInstance(inst)
	defer li.Stop()

	info := &repopath.WorktreeInfo{IsWorktree: true, MainRepoRoot: "/tmp/main-repo", GitHubOwner: "detected-owner", GitHubRepo: "detected-repo"}

	const iterations = 200
	start := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		<-start
		for n := 0; n < iterations; n++ {
			inst.SetGitHubResolution(domain.GitHubResolution{
				Branch: "resolved-branch",
				Owner:  "octocat",
				Repo:   "Hello-World",
			})
		}
	}()

	go func() {
		defer wg.Done()
		<-start
		for n := 0; n < iterations; n++ {
			_ = inst.sendSyncErr(func(s *instanceState) error {
				applyWorktreeDetectionLocked(s, info)
				return nil
			})
		}
	}()

	close(start)
	wg.Wait()
}
