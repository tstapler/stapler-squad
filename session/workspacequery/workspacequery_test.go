package workspacequery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestValidatePath_should_RejectRelativeTraversalOutOfHome(t *testing.T) {
	t.Parallel()
	home := filepath.Join(t.TempDir(), "home")
	if err := ValidatePath("../../outside", t.TempDir(), home); err == nil {
		t.Fatal("expected a traversal error for a relative '..' path that resolves outside home")
	}
}

func TestValidatePath_should_Allow_When_PathIsAbsoluteInsideHomeOrHomeIsUnknown(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	home := t.TempDir()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct{ name, target, home string }{
		{"absolute with dotdot", "/tmp/../tmp/x", home},
		{"absolute in repo", filepath.Join(repo, "sub"), home},
		{"relative without dotdot", "sub/dir", home},
		{"relative dotdot staying inside home", filepath.Join("..", filepath.Base(cwd), "x"), filepath.Dir(cwd)},
		{"dotdot with unknown home", "../../outside", ""},
	}
	for _, c := range cases {
		if err := ValidatePath(c.target, repo, c.home); err != nil {
			t.Errorf("%s: ValidatePath(%q) = %v, want nil", c.name, c.target, err)
		}
	}
}

func TestDescribe_should_RequirePath(t *testing.T) {
	t.Parallel()
	if _, err := Describe(""); err == nil {
		t.Fatal("expected an error for an empty repository path")
	}
}

func TestDescribe_should_ReportGitRepo(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "dirty.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, err := Describe(repo)
	if err != nil {
		t.Fatalf("Describe: %v", err)
	}
	if info.VCSType != "git" || !info.HasGit || info.RepoPath != repo || info.CurrentBookmark != "main" {
		t.Fatalf("unexpected info: %+v", info)
	}
	if !info.HasUncommittedChanges || info.ModifiedFileCount != 1 || info.CurrentRevision == "" {
		t.Fatalf("expected one uncommitted file and a revision: %+v", info)
	}
}

func TestListTargets_should_ListLocalBookmarksAndRecentRevisions(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)

	targets, err := ListTargets(repo)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	if targets.VCSType != "git" {
		t.Fatalf("VCSType = %q", targets.VCSType)
	}
	var sawMain bool
	for _, b := range targets.Bookmarks {
		if b.IsRemote {
			t.Errorf("remote bookmark %q leaked into targets", b.Name)
		}
		sawMain = sawMain || b.Name == "main"
	}
	if !sawMain || len(targets.RecentRevisions) == 0 {
		t.Fatalf("expected main and at least one revision: %+v", targets)
	}
}

func TestListTargets_should_RequirePathAndFailOutsideARepo(t *testing.T) {
	t.Parallel()
	if _, err := ListTargets(""); err == nil {
		t.Fatal("expected an error for an empty repository path")
	}
	missing := filepath.Join(t.TempDir(), "not-a-repo")
	if _, err := ListTargets(missing); err == nil {
		t.Fatal("expected a detection error outside a repository")
	}
	if _, err := os.Stat(missing); err != nil {
		t.Fatalf("ListTargets should create the directory before detecting: %v", err)
	}
}

func TestDescribe_should_ReturnEmptyDetails_When_NoVCSIsDetected(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	info, err := Describe(dir)
	if err != nil {
		t.Fatalf("Describe must not fail when the VCS client cannot answer: %v", err)
	}
	if info.RepoPath != dir || info.VCSType != "" || info.HasGit || info.CurrentBookmark != "" || info.ModifiedFileCount != 0 {
		t.Fatalf("expected only the repo path to be set: %+v", info)
	}
}

func TestListTargets_should_SkipRemoteBookmarks(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	sessiontest.RunGit(t, repo, "update-ref", "refs/remotes/origin/feature", "HEAD")

	targets, err := ListTargets(repo)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	for _, b := range targets.Bookmarks {
		if strings.Contains(b.Name, "origin") || b.IsRemote {
			t.Errorf("remote bookmark %+v must be skipped", b)
		}
	}
	if len(targets.Bookmarks) == 0 {
		t.Fatal("local bookmarks must still be listed")
	}
}

func TestListTargets_should_CapRecentRevisionsAtTen(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	for n := 0; n < 12; n++ {
		sessiontest.RunGit(t, repo, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "--allow-empty", "-m", "c")
	}

	targets, err := ListTargets(repo)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	if got := len(targets.RecentRevisions); got != 10 {
		t.Fatalf("len(RecentRevisions) = %d, want 10", got)
	}
	if !targets.RecentRevisions[0].IsCurrent || targets.RecentRevisions[0].ID == "" || targets.RecentRevisions[0].ShortID == "" {
		t.Fatalf("newest revision should be current with ids: %+v", targets.RecentRevisions[0])
	}
}

func TestListTargets_should_MapWorktrees(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	wtPath := filepath.Join(t.TempDir(), "linked")
	sessiontest.RunGit(t, repo, "worktree", "add", "-b", "linked-branch", wtPath)

	targets, err := ListTargets(repo)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	var found *WorktreeTarget
	for i, wt := range targets.Worktrees {
		if filepath.Base(wt.Path) == "linked" {
			found = &targets.Worktrees[i]
		}
	}
	if found == nil {
		t.Fatalf("linked worktree missing: %+v", targets.Worktrees)
	}
	if found.Bookmark != "linked-branch" || found.RevisionID == "" || found.Name == "" {
		t.Fatalf("worktree fields not mapped: %+v", *found)
	}
}
