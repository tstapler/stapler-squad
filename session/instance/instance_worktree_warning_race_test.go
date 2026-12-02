package instance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/instance/fields"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

// The divergence warning must be written under i.mu: a legacy setter's snapshot build on
// another goroutine reads CreationWarning, so an unlocked write is a data race (run with -race).
func TestSetupFirstTimeWorktree_NewWorktree_should_NotRaceWithSnapshotWriters_When_CreationWarningIsSet(t *testing.T) {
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
	sessiontest.RunGit(t, work, "checkout", "-b", "unrelated-in-progress-work")
	require.NoError(t, os.WriteFile(filepath.Join(work, "unrelated.txt"), []byte("unrelated\n"), 0o644))
	sessiontest.RunGit(t, work, "add", "unrelated.txt")
	sessiontest.RunGit(t, work, "commit", "-m", "unrelated in-progress commit")

	inst, err := NewInstance(InstanceOptions{
		Title:       "warning-race",
		Path:        work,
		Program:     "claude",
		SessionType: domain.SessionTypeNewWorktree,
	})
	require.NoError(t, err)

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
				inst.MarkViewed()
			}
		}
	}()

	require.NoError(t, inst.setupFirstTimeWorktree())
	close(stop)
	<-done
	require.NotEmpty(t, inst.GetCreationWarning())
}

// A retried setup whose repo no longer diverges must clear the warning the first attempt set.
func TestSetupFirstTimeWorktree_NewWorktree_should_ClearCreationWarning_When_RetryNoLongerDiverges(t *testing.T) {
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
	sessiontest.RunGit(t, work, "checkout", "-b", "unrelated-in-progress-work")
	require.NoError(t, os.WriteFile(filepath.Join(work, "unrelated.txt"), []byte("unrelated\n"), 0o644))
	sessiontest.RunGit(t, work, "add", "unrelated.txt")
	sessiontest.RunGit(t, work, "commit", "-m", "unrelated in-progress commit")

	inst, err := NewInstance(InstanceOptions{Title: "warning-retry", Path: work, Program: "claude", SessionType: domain.SessionTypeNewWorktree})
	require.NoError(t, err)
	require.NoError(t, inst.setupFirstTimeWorktree())
	require.NotEmpty(t, inst.GetCreationWarning())

	sessiontest.RunGit(t, work, "checkout", "main")
	require.NoError(t, inst.setupFirstTimeWorktree())

	require.Empty(t, inst.GetCreationWarning())
}

func TestUpdateDiffStats_should_PauseSession_When_WorktreeDirectoryIsGone(t *testing.T) {
	t.Parallel()
	gone := filepath.Join(t.TempDir(), "gone")
	inst := NewWithData(fields.Data{Title: "pause-on-missing-worktree", UUID: "sess-pause-missing-wt", Status: domain.Active})
	inst.SetGitWorktree(git.NewGitWorktreeFromStorage("/fake/repo", gone, "pause-on-missing-worktree", "b", "abc")) // marks started

	require.NoError(t, inst.UpdateDiffStats())
	require.Equal(t, domain.Paused, inst.Snapshot().Status)
	require.Nil(t, inst.GetDiffStats())

	require.NoError(t, inst.UpdateDiffStats(), "an already-paused session is left alone")
	require.Equal(t, domain.Paused, inst.Snapshot().Status)
}
