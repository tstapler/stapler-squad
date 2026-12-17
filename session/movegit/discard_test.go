package movegit

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

const discardBranch = "claudesquad/fix"

func fetchInput(r *rig, target, wt string) FetchInput {
	return FetchInput{RepoDir: target, WorktreePath: wt, Branch: discardBranch, MoveID: testMoveID, Tip: r.tipB}
}

func publishedTarget(t *testing.T, r *rig) string {
	t.Helper()
	_, err := r.g.PublishRef(context.Background(), r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	return targetClone(t, r)
}

func branchExists(t *testing.T, r *rig, target string) bool {
	t.Helper()
	ok, err := r.g.Backend.RefExists(context.Background(), localLoc(target), backend.RefName("refs/heads/"+discardBranch))
	require.NoError(t, err)
	return ok
}

func TestDiscardFetched_should_RemoveWorktreeRegistrationAndTheBranchTheMoveCreated(t *testing.T) {
	t.Parallel()
	r := newRig(t, discardBranch)
	ctx := context.Background()
	target := publishedTarget(t, r)
	wt := filepath.Join(t.TempDir(), "move-aaaa")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt)))
	require.True(t, branchExists(t, r, target))

	require.NoError(t, r.g.DiscardFetched(ctx, wt, testMoveID))

	require.NoDirExists(t, wt)
	require.NotContains(t, rawGit(t, target, "worktree", "list", "--porcelain"), wt, "registration pruned")
	require.False(t, branchExists(t, r, target), "the move created the branch, so it goes")
	require.NoError(t, r.g.DiscardFetched(ctx, wt, testMoveID), "idempotent")
}

func TestDiscardFetched_should_KeepABranchTheMoveDidNotCreate(t *testing.T) {
	t.Parallel()
	r := newRig(t, discardBranch)
	ctx := context.Background()
	target := publishedTarget(t, r)
	rawGit(t, target, "branch", discardBranch, string(r.tipB)) // the user's own branch, already at the tip
	wt := filepath.Join(t.TempDir(), "move-bbbb")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt)))

	require.NoError(t, r.g.DiscardFetched(ctx, wt, testMoveID))

	require.NoDirExists(t, wt)
	require.True(t, branchExists(t, r, target), "a pre-existing branch is not ours to delete")
}

func TestDiscardFetched_should_KeepTheBranch_When_CheckedOutElsewhere(t *testing.T) {
	t.Parallel()
	r := newRig(t, discardBranch)
	ctx := context.Background()
	target := publishedTarget(t, r)
	wt := filepath.Join(t.TempDir(), "move-cccc")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt)))
	rawGit(t, target, "worktree", "remove", "--force", wt)
	other := filepath.Join(t.TempDir(), "other")
	rawGit(t, target, "worktree", "add", "-q", other, discardBranch) // someone checks the branch out
	require.NoError(t, os.MkdirAll(wt, 0o700))                        // and our worktree dir is a leftover

	require.NoError(t, r.g.DiscardFetched(ctx, wt, testMoveID))

	require.True(t, branchExists(t, r, target))
	require.DirExists(t, other)
}

func TestFetchIntoWorktree_should_SelfHeal_When_APriorAbortedAttemptLeftItsWorktree(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(t *testing.T, r *rig, target, wt string){
		"registered_and_on_disk": func(t *testing.T, r *rig, target, wt string) {},
		"registered_but_missing": func(t *testing.T, r *rig, target, wt string) { require.NoError(t, os.RemoveAll(wt)) },
		"on_disk_not_registered": func(t *testing.T, r *rig, target, wt string) {
			rawGit(t, target, "worktree", "remove", "--force", wt)
			require.NoError(t, os.MkdirAll(wt, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(wt, "junk"), []byte("x"), 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newRig(t, discardBranch)
			ctx := context.Background()
			target := publishedTarget(t, r)
			wt := filepath.Join(t.TempDir(), "move-dddd")
			require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt)))
			leave(t, r, target, wt) // the branch and the worktree outlive the aborted attempt

			require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt)), "the retry must not trip over the leftover")

			require.Equal(t, string(r.tipB), strings.TrimSpace(rawGit(t, wt, "rev-parse", "HEAD")))
			require.NoError(t, r.g.DiscardFetched(ctx, wt, testMoveID))
			require.False(t, branchExists(t, r, target), "a retry keeps the first attempt's creation record")
		})
	}
}

func TestDiscardFetched_should_IgnoreARecordLeftByAnotherMove(t *testing.T) {
	t.Parallel()
	r := newRig(t, discardBranch)
	ctx := context.Background()
	target := publishedTarget(t, r)
	wt := filepath.Join(t.TempDir(), "move-eeee")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt))) // marker: created, testMoveID

	require.NoError(t, r.g.DiscardFetched(ctx, wt, "01J5OTHERMOVE00000000000000"))

	require.DirExists(t, wt, "a stale record of an earlier move must not delete the session's worktree")
	require.True(t, branchExists(t, r, target))
}

func TestFetchIntoWorktree_should_NotInheritCreationFromAnotherMovesRecord(t *testing.T) {
	t.Parallel()
	r := newRig(t, discardBranch)
	ctx := context.Background()
	target := publishedTarget(t, r)
	wt := filepath.Join(t.TempDir(), "move-ffff")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, fetchInput(r, target, wt))) // earlier move created the branch
	second := fetchInput(r, target, wt)
	second.MoveID = "01J5OTHERMOVE00000000000000"
	require.NoError(t, r.g.FetchIntoWorktree(ctx, second)) // the branch is now the user's

	require.NoError(t, r.g.DiscardFetched(ctx, wt, second.MoveID))

	require.True(t, branchExists(t, r, target), "the later move did not create the branch")
}
