package instance

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	ssqlog "github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// TestCreateBacklogWorktree_Succeeds_When_RepoHasWorktreeConfigExtension drives the full
// session-start path (resolve default branch -> create worktree) on a repo with
// extensions.worktreeConfig=true, the state behind "core.repositoryformatversion does not
// support extension: worktreeconfig" failing async session start.
func TestCreateBacklogWorktree_Succeeds_When_RepoHasWorktreeConfigExtension(t *testing.T) {
	origin := t.TempDir()
	sessiontest.RunGitOrFail(t, origin, "init", "-b", "main")
	sessiontest.RunGitOrFail(t, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "init")
	mainRepo := sessiontest.CloneWithOrigin(t, origin)
	sessiontest.RunGitOrFail(t, mainRepo, "config", "extensions.worktreeConfig", "true")

	wt, err := CreateBacklogWorktree(mainRepo, "wtc-item", "")
	if err != nil {
		t.Fatalf("CreateBacklogWorktree failed on a worktreeConfig=true repo: %v", err)
	}
	if _, statErr := os.Stat(wt); statErr != nil {
		t.Fatalf("worktree dir %q missing: %v", wt, statErr)
	}
}

// TestCreateBacklogWorktree_AnchorsAtMainRepo_When_RepoPathIsAWorktree verifies
// CreateBacklogWorktree end-to-end when given a worktree's path (rather than the main
// checkout) as repoPath: it must still succeed, branching from the main repo's default
// branch tip, rather than erroring or misbehaving because GetMainRepoPath's resolution
// wasn't wired in.
func TestCreateBacklogWorktree_AnchorsAtMainRepo_When_RepoPathIsAWorktree(t *testing.T) {
	// Not t.Parallel(): this test swaps the log package's injectable slog seam
	// to capture CreateBacklogWorktree's log output, which would race other
	// parallel tests' logging.
	origin := t.TempDir()
	originRepo, err := git.PlainInit(origin, false)
	if err != nil {
		t.Fatalf("PlainInit(origin) failed: %v", err)
	}
	originWT, err := originRepo.Worktree()
	if err != nil {
		t.Fatalf("Worktree failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(origin, "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := originWT.Add("f.txt"); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	mainTip, err := originWT.Commit("init", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com"}})
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	sessiontest.RunGitOrFail(t, origin, "branch", "-M", "main")

	mainRepo := sessiontest.CloneWithOrigin(t, origin)

	// Simulate a backlog item whose RepoPath got stored as a worktree's own directory —
	// an agent running inside one filed the item using its own CWD instead of the main
	// checkout. First create a stand-in worktree via a real backlog spawn.
	anchorWorktree, err := CreateBacklogWorktree(mainRepo, "anchor-item", "")
	if err != nil {
		t.Fatalf("CreateBacklogWorktree(mainRepo) failed: %v", err)
	}
	wantMain, err := filepath.EvalSymlinks(mainRepo)
	if err != nil {
		t.Fatalf("EvalSymlinks(mainRepo) failed: %v", err)
	}

	// Capture slog output (at Debug level, since the line asserted on below logs at
	// Debug) to verify which repo path CreateBacklogWorktree actually operated
	// against — the resulting branch's commit history alone isn't a reliable signal:
	// go-git's Head() resolution against a *linked worktree* path (rather than the
	// main repo) is unreliable enough that, pre-fix, this exact scenario was
	// misdetected as an unborn (zero-commit) repo and took the ambient-HEAD fallback
	// instead — which still happened to branch from the right commit here only
	// because that fallback shells out to real git, not because the resolution was
	// actually correct.
	var logBuf bytes.Buffer
	prevLogger := ssqlog.SetSlogDefaultForTest(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer ssqlog.SetSlogDefaultForTest(prevLogger)

	childWorktree, err := CreateBacklogWorktree(anchorWorktree, "child-item", "")
	if err != nil {
		t.Fatalf("CreateBacklogWorktree(anchorWorktree) failed: %v", err)
	}

	logOutput := logBuf.String()
	if strings.Contains(logOutput, "no default branch found and repo has no commits yet") {
		t.Errorf("CreateBacklogWorktree(anchorWorktree) took the unborn-repo/ambient-HEAD fallback — GetMainRepoPath resolution did not take effect; log:\n%s", logOutput)
	}
	if !strings.Contains(logOutput, `defaultBranch=main`) {
		t.Errorf("expected a debug log confirming resolution against the main branch; log:\n%s", logOutput)
	}
	if !strings.Contains(logOutput, "repoPath="+wantMain) {
		t.Errorf("CreateBacklogWorktree did not operate against the resolved main repo path %q; log:\n%s", wantMain, logOutput)
	}

	base := strings.TrimSpace(sessiontest.RunGitOutputOrFail(t, childWorktree, "merge-base", "HEAD", mainTip.String()))
	if base != mainTip.String() {
		t.Errorf("child worktree's branch point = %s, want origin's main tip %s (must branch from the resolved main repo, not the anchor worktree)", base, mainTip)
	}
}

// TestCreateBacklogWorktree_BranchesFromFetchedOriginTip_NotAmbientHead guards
// freshness end to end: origin's main advances after the clone and the clone's
// checked-out HEAD sits on a diverged branch, yet the new worktree must start
// at origin's current main tip.
func TestCreateBacklogWorktree_BranchesFromFetchedOriginTip_NotAmbientHead(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	sessiontest.RunGitOrFail(t, origin, "init", "-b", "main")
	sessiontest.RunGitOrFail(t, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "init")

	clone := sessiontest.CloneWithOrigin(t, origin)
	sessiontest.RunGitOrFail(t, clone, "checkout", "-b", "stale-feature")
	sessiontest.RunGitOrFail(t, clone, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "diverged local work")

	sessiontest.RunGitOrFail(t, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--allow-empty", "-m", "newer origin commit")
	originTip := strings.TrimSpace(sessiontest.RunGitOutputOrFail(t, origin, "rev-parse", "main"))

	worktreePath, err := CreateBacklogWorktree(clone, "fresh-base-item", "")
	if err != nil {
		t.Fatalf("CreateBacklogWorktree failed: %v", err)
	}
	head := strings.TrimSpace(sessiontest.RunGitOutputOrFail(t, worktreePath, "rev-parse", "HEAD"))
	if head != originTip {
		t.Errorf("worktree HEAD = %s, want freshly fetched origin/main tip %s", head, originTip)
	}
}

// TestCreateBacklogWorktree_UsesExplicitBaseBranch_When_Set is the opt-in
// override's end-to-end test: with baseBranch set, the new worktree must
// fork from that branch's tip, not the repo's default branch.
func TestCreateBacklogWorktree_UsesExplicitBaseBranch_When_Set(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	originRepo, err := git.PlainInit(origin, false)
	if err != nil {
		t.Fatalf("PlainInit(origin) failed: %v", err)
	}
	originWT, err := originRepo.Worktree()
	if err != nil {
		t.Fatalf("Worktree failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(origin, "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := originWT.Add("f.txt"); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := originWT.Commit("init", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com"}}); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	sessiontest.RunGitOrFail(t, origin, "branch", "-M", "main")
	sessiontest.RunGitOrFail(t, origin, "checkout", "-b", "release-2.0")
	sessiontest.RunGitOrFail(t, origin, "commit", "--allow-empty", "-m", "release commit")
	releaseTip := strings.TrimSpace(sessiontest.RunGitOutputOrFail(t, origin, "rev-parse", "release-2.0"))
	sessiontest.RunGitOrFail(t, origin, "checkout", "main")

	mainRepo := sessiontest.CloneWithOrigin(t, origin)

	worktreePath, err := CreateBacklogWorktree(mainRepo, "explicit-base-item", "release-2.0")
	if err != nil {
		t.Fatalf("CreateBacklogWorktree(baseBranch=release-2.0) failed: %v", err)
	}

	head := strings.TrimSpace(sessiontest.RunGitOutputOrFail(t, worktreePath, "rev-parse", "HEAD"))
	if head != releaseTip {
		t.Errorf("worktree HEAD = %s, want release-2.0's tip %s (must fork from the explicit base_branch override, not the default branch)", head, releaseTip)
	}
}

// TestCreateBacklogWorktree_ErrorsLoudly_When_ExplicitBaseBranchDoesNotExist
// verifies a nonexistent explicit base_branch is a hard error rather than a
// silent fallback to the default branch — the caller opted out on purpose.
func TestCreateBacklogWorktree_ErrorsLoudly_When_ExplicitBaseBranchDoesNotExist(t *testing.T) {
	t.Parallel()
	origin := t.TempDir()
	originRepo, err := git.PlainInit(origin, false)
	if err != nil {
		t.Fatalf("PlainInit(origin) failed: %v", err)
	}
	originWT, err := originRepo.Worktree()
	if err != nil {
		t.Fatalf("Worktree failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(origin, "f.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("WriteFile failed: %v", err)
	}
	if _, err := originWT.Add("f.txt"); err != nil {
		t.Fatalf("Add failed: %v", err)
	}
	if _, err := originWT.Commit("init", &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com"}}); err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	sessiontest.RunGitOrFail(t, origin, "branch", "-M", "main")
	mainRepo := sessiontest.CloneWithOrigin(t, origin)

	_, err = CreateBacklogWorktree(mainRepo, "bad-base-item", "does-not-exist-anywhere")
	if err == nil {
		t.Fatal("CreateBacklogWorktree(baseBranch=does-not-exist-anywhere) succeeded; want an error")
	}
	if !strings.Contains(err.Error(), "does-not-exist-anywhere") {
		t.Errorf("error = %q, want it to name the missing base_branch", err.Error())
	}
}

// TestCreateBacklogWorktree_should_Error_When_RepoPathIsEmpty guards the production
// (not test-only) mechanism that can reach this exact corruption: a BacklogItem can
// legitimately have an empty RepoPath (CreateBacklogItem never requires one, and
// TransitionBacklogItemStatus's guards never check it — Idea->Ready is a directly
// legal transition per session/domain/backlog.go's validTransitions map), so an item
// can reach SpawnSessionFromItem with RepoPath still "". Without this guard,
// ResolveSessionPath("") would silently resolve to the calling process's own cwd via
// filepath.Abs("") — for the live server process, that's this repo's own real
// checkout. Asserts on the error directly rather than chdir'ing into a fake repo: this
// guard returns before ResolveSessionPath is ever called, so no real cwd interaction
// happens for it to observe.
func TestCreateBacklogWorktree_should_Error_When_RepoPathIsEmpty(t *testing.T) {
	_, err := CreateBacklogWorktree("", "empty-repopath-item", "")
	if err == nil {
		t.Fatal("CreateBacklogWorktree(\"\", ...) succeeded; want an error rather than silently operating against cwd")
	}
	if !strings.Contains(err.Error(), "repoPath must not be empty") {
		t.Errorf("CreateBacklogWorktree(\"\", ...) error = %q, want it to mention repoPath must not be empty", err.Error())
	}
}
