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
	home, err := os.UserHomeDir()
	if err != nil || home == "" || home == "/" {
		t.Skip("needs a home directory other than /")
	}
	err = ValidatePath(strings.Repeat("../", 40)+"tmp/x", t.TempDir())
	if err == nil {
		t.Fatal("expected a traversal error for a relative path that leaves the home directory")
	}
}

func TestValidatePath_should_Allow_When_PathIsAbsoluteOrStaysInsideHome(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	for _, p := range []string{filepath.Join(repo, "sub"), "/", "/tmp/../tmp/x"} {
		if err := ValidatePath(p, repo); err != nil {
			t.Errorf("ValidatePath(%q) = %v, want nil (absolute paths and in-repo paths are allowed)", p, err)
		}
	}
	if err := ValidatePath("sub/dir", repo); err != nil {
		t.Errorf("relative path without '..' must pass: %v", err)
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
