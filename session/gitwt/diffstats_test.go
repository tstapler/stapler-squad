package gitwt

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestRefreshDiffStats_should_ClearStats_When_NotStarted(t *testing.T) {
	t.Parallel()
	gm := &Manager{}
	gm.SetDiffStats(&git.DiffStats{Added: 3})

	out := gm.RefreshDiffStats(DiffStatsInput{Started: false})

	if out != (DiffStatsOutcome{}) {
		t.Fatalf("outcome = %+v, want zero", out)
	}
	if gm.GetDiffStats() != nil {
		t.Fatal("stats must be cleared for a session that has not started")
	}
}

func TestRefreshDiffStats_should_KeepStats_When_Paused(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	head, err := git.GetHeadCommitSHA(repo)
	if err != nil {
		t.Fatalf("GetHeadCommitSHA: %v", err)
	}
	gm := &Manager{}
	gm.SetDirBaseSHA(head) // a refresh would replace the stats below
	prior := &git.DiffStats{Added: 3}
	gm.SetDiffStats(prior)

	out := gm.RefreshDiffStats(DiffStatsInput{Started: true, Paused: true, WorkingDir: repo})

	if out != (DiffStatsOutcome{}) {
		t.Fatalf("outcome = %+v, want zero", out)
	}
	if gm.GetDiffStats() != prior {
		t.Fatal("a paused session must keep its last stats")
	}
}

func TestRefreshDiffStats_should_DoNothing_When_DirectorySessionHasNoBaseSHA(t *testing.T) {
	t.Parallel()
	gm := &Manager{}

	out := gm.RefreshDiffStats(DiffStatsInput{Started: true, WorkingDir: t.TempDir()})

	if out != (DiffStatsOutcome{}) || gm.GetDiffStats() != nil || gm.DiffStatsFresh() {
		t.Fatalf("expected no-op, got outcome=%+v stats=%v fresh=%v", out, gm.GetDiffStats(), gm.DiffStatsFresh())
	}
}

func TestRefreshDiffStats_should_StoreCommittedRangeDiff_When_DirectorySessionHasBaseSHA(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	base, err := git.GetHeadCommitSHA(repo)
	if err != nil {
		t.Fatalf("GetHeadCommitSHA: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repo, "added.txt"), []byte("one\ntwo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	commitAll(t, repo)

	gm := &Manager{}
	gm.SetDirBaseSHA(base)
	out := gm.RefreshDiffStats(DiffStatsInput{Started: true, WorkingDir: repo})

	if out != (DiffStatsOutcome{}) {
		t.Fatalf("outcome = %+v, want zero", out)
	}
	stats := gm.GetDiffStats()
	if stats == nil || stats.Added == 0 {
		t.Fatalf("expected a diff with added lines, got %+v", stats)
	}
	if gm.GetHasCommitsAhead() {
		t.Fatal("directory sessions never set the ahead signal")
	}
}

func TestRefreshDiffStats_should_RequestPauseAndClear_When_WorktreeDirIsGone(t *testing.T) {
	t.Parallel()
	gm := &Manager{}
	gm.SetWorktree(git.NewGitWorktreeFromStorage("/fake/repo", filepath.Join(t.TempDir(), "missing"), "s", "b", "abc"))
	gm.SetDiffStats(&git.DiffStats{Added: 1})
	gm.SetHasCommitsAhead(true)

	out := gm.RefreshDiffStats(DiffStatsInput{Started: true})

	if !out.NeedsPause || out.Err != nil {
		t.Fatalf("outcome = %+v, want NeedsPause only", out)
	}
	if gm.GetDiffStats() != nil || gm.GetHasCommitsAhead() {
		t.Fatal("stats and ahead signal must be cleared when the worktree is gone")
	}
}

func TestRefreshDiffStats_should_SetAheadSignal_When_BranchHasCommitsOnTopOfMain(t *testing.T) {
	t.Parallel()
	repo := sessiontest.SetupTestGitRepo(t)
	wt, _, err := git.NewGitWorktree(repo, "refresh-diff-ahead")
	if err != nil {
		t.Fatalf("NewGitWorktree: %v", err)
	}
	if err := wt.Setup(); err != nil {
		t.Fatalf("Setup: %v", err)
	}
	if err := os.WriteFile(filepath.Join(wt.GetWorktreePath(), "new.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := wt.CommitChanges("add new.txt"); err != nil {
		t.Fatalf("CommitChanges: %v", err)
	}
	gm := &Manager{}
	gm.SetWorktree(wt)

	out := gm.RefreshDiffStats(DiffStatsInput{Started: true})

	if out != (DiffStatsOutcome{}) {
		t.Fatalf("outcome = %+v, want zero", out)
	}
	if !gm.GetHasCommitsAhead() || gm.GetDiffStats() == nil || !gm.DiffStatsFresh() {
		t.Fatalf("ahead=%v stats=%v fresh=%v", gm.GetHasCommitsAhead(), gm.GetDiffStats(), gm.DiffStatsFresh())
	}
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	repo, err := git.OpenRepo(dir)
	if err != nil {
		t.Fatalf("PlainOpen: %v", err)
	}
	w, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	if err := w.AddWithOptions(&gogit.AddOptions{All: true}); err != nil {
		t.Fatalf("Add: %v", err)
	}
	sig := &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}
	if _, err := w.Commit("add", &gogit.CommitOptions{Author: sig, Committer: sig}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

func TestRefreshDiffStats_should_ReturnErrorAndKeepCachedState_When_DiffFails(t *testing.T) {
	t.Parallel()
	wt := git.NewGitWorktreeFromStorage("/fake/repo", t.TempDir(), "s", "b", "abc")
	diffErr := errors.New("boom")
	gm := &Manager{computeDiff: func() (*git.DiffStats, bool) { return &git.DiffStats{Error: diffErr}, false }}
	gm.SetWorktree(wt)
	prior := &git.DiffStats{Added: 9}
	gm.SetDiffStats(prior)
	gm.SetHasCommitsAhead(true)

	out := gm.RefreshDiffStats(DiffStatsInput{Started: true})

	if !errors.Is(out.Err, diffErr) || out.NeedsPause {
		t.Fatalf("outcome = %+v, want a wrapped diff error and no pause", out)
	}
	if gm.GetDiffStats() != prior || !gm.GetHasCommitsAhead() {
		t.Fatal("a failed diff must leave the cached stats and ahead signal untouched")
	}
}
