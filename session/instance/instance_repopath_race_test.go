package instance

import (
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
	"github.com/tstapler/stapler-squad/session/repopath"
	"github.com/tstapler/stapler-squad/session/vcs"
)

// getRepoPath runs on RPC goroutines while worktree detection writes MainRepoPath under i.mu; an
// unguarded read is a data race (run with -race).
func TestGetRepoPath_should_NotRaceWithWorktreeDetection_When_MainRepoPathIsWritten(t *testing.T) {
	t.Parallel()
	main := t.TempDir()
	inst := NewWithData(fields.Data{Title: "repo-path-race", Path: t.TempDir()})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for n := 0; n < 200; n++ {
			_ = inst.applyWorktreeInfo(&repopath.WorktreeInfo{IsWorktree: true, MainRepoRoot: main})
		}
	}()
	go func() {
		defer wg.Done()
		for n := 0; n < 200; n++ {
			_ = inst.getRepoPath()
		}
	}()
	wg.Wait()

	if got := inst.getRepoPath(); got != main {
		t.Fatalf("getRepoPath() = %q, want %q", got, main)
	}
}

// fakeWorktreeVCS answers only ListWorktrees; embedding the interface leaves every other method
// nil, so an unexpected call panics.
type fakeWorktreeVCS struct {
	vcs.VCS
	worktrees []vcs.Worktree
}

func (f fakeWorktreeVCS) ListWorktrees() ([]vcs.Worktree, error) { return f.worktrees, nil }

// switchWorktree installs the new worktree wrapper while RPC goroutines read it through
// getRepoPath; the manager's own lock must cover both sides (run with -race).
func TestSwitchWorktree_should_NotRaceWithGetRepoPath_When_WorktreeWrapperIsReplaced(t *testing.T) {
	t.Parallel()
	target := sessiontest.SetupTestGitRepo(t)
	inst := NewWithData(fields.Data{Title: "switch-worktree-race", Path: t.TempDir()})
	client := fakeWorktreeVCS{worktrees: []vcs.Worktree{{Name: "wt", Path: target}}}

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		defer close(done)
		for n := 0; n < 30; n++ {
			if err := inst.switchWorktree(client, WorkspaceSwitchRequest{Target: target}, &WorkspaceSwitchResult{}); err != nil {
				t.Errorf("switchWorktree: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			default:
				_ = inst.getRepoPath()
			}
		}
	}()
	wg.Wait()

	if !inst.HasGitWorktree() {
		t.Fatal("expected the switched worktree to be installed")
	}
}
