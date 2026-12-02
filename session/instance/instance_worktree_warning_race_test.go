package instance

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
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
