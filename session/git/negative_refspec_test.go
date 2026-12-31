package git

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Coder dev workspaces configure negative fetch refspecs; go-git used to reject
// them with "malformed refspec, separators are wrong", so the repo looked invalid.
func TestOpenRepo_ShouldOpenRepoWithNegativeFetchRefspecs(t *testing.T) {
	t.Parallel()
	skipIfStock(t) // stock go-git lacks the fork's negative fetch refspecs
	repo := t.TempDir()
	runGit(t, repo, "init", "-b", "main")
	runGit(t, repo, "remote", "add", "origin", "https://example.com/x.git")
	runGit(t, repo, "config", "--add", "remote.origin.fetch", "^refs/heads/pull.request.*")
	runGit(t, repo, "config", "--add", "remote.origin.fetch", "^refs/heads/@*")
	// Oracle: the git CLI itself reads the config.
	runGit(t, repo, "config", "--get-all", "remote.origin.fetch")

	r, err := OpenRepo(repo)
	require.NoError(t, err)
	remote, err := r.Remote("origin")
	require.NoError(t, err)
	assert.Len(t, remote.Config().Fetch, 3)
	assert.True(t, IsGitRepo(repo))
}
