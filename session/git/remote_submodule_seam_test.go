package git

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/tmux"
)

// submoduleBackend answers only ListSubmodules; any other Backend method panics on the nil embed.
type submoduleBackend struct {
	backend.Backend
	subs  []backend.RepoPath
	calls int
}

func (b *submoduleBackend) ListSubmodules(context.Context, backend.RepoLocation) ([]backend.RepoPath, error) {
	b.calls++
	return b.subs, nil
}

func TestRefuseRemoteSubmodules_should_AskTheBackend_When_ListingSubmodules(t *testing.T) {
	t.Parallel()
	be := &submoduleBackend{subs: []backend.RepoPath{"vendored"}}
	g := &GitWorktree{worktreePath: "/wt", runner: tmux.LocalRunner{}, refBackend: be}

	err := g.refuseRemoteSubmodules(context.Background(), backend.Local{Root: "/wt"})

	require.ErrorIs(t, err, ErrUncommittedAfterCommit)
	assert.Contains(t, err.Error(), `remote submodule "vendored"`)
	assert.Equal(t, 1, be.calls, "the submodule listing must go through the backend seam")
}
