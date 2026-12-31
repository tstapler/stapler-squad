package git

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
)

func commitContent(t *testing.T, repo, name, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(content), 0o644))
	runGit(t, repo, "add", name)
	runGit(t, repo, "commit", "-m", content)
}

// Concluding a paused merge or a conflicted cherry-pick with `git commit` writes
// its own reflog form; once landed, that entry is the only proof of authorship.
func TestCountAuthoredCommits_should_CountConcludedCommits_When_Landed(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		reflogAction string
		want         int
		arrange      func(t *testing.T, repo string)
	}{
		"merge": {"commit (merge):", 1, func(t *testing.T, repo string) {
			runGit(t, repo, "checkout", "main")
			commitContent(t, repo, "other.txt", "someone else's commit")
			runGit(t, repo, "checkout", "feature")
			runGit(t, repo, "merge", "--no-ff", "--no-commit", "main")
			runGit(t, repo, "commit", "-m", "merge main")
		}},
		"cherry-pick": {"commit (cherry-pick):", 2, func(t *testing.T, repo string) {
			runGit(t, repo, "checkout", "-b", "sibling")
			commitContent(t, repo, "f.txt", "sibling's version")
			runGit(t, repo, "checkout", "feature")
			commitContent(t, repo, "f.txt", "feature's version")
			pick := safeexec.CommandContext(context.Background(), "git", "cherry-pick", "sibling")
			pick.Dir = repo
			require.Error(t, pick.Run(), "scenario needs a conflict")
			require.NoError(t, os.WriteFile(filepath.Join(repo, "f.txt"), []byte("resolved"), 0o644))
			runGit(t, repo, "add", "f.txt")
			runGit(t, repo, "commit", "--no-edit")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo := setupTestRepo(t)
			base := strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
			runGit(t, repo, "checkout", "-b", "feature")
			tc.arrange(t, repo)
			require.Contains(t, runGit(t, repo, "reflog", "show", "feature"), tc.reflogAction)
			head := strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))
			runGit(t, repo, "checkout", "main")
			runGit(t, repo, "merge", "--ff-only", "feature")

			got, err := CountAuthoredCommits(context.Background(), repo, "feature", "main", base, head)

			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}
