package instance

import (
	"sync"
	"testing"

	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/repopath"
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
