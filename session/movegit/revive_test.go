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

const reviveBranch = "claudesquad/fix"

// heldClone is a target clone whose working directory holds reviveBranch at tipA, the shape of the
// worktree an earlier move left behind.
func heldClone(t *testing.T, r *rig) string {
	t.Helper()
	held := targetClone(t, r)
	rawGit(t, held, "checkout", "-q", "-b", reviveBranch, string(r.tipA))
	return held
}

func head(t *testing.T, dir string) string {
	return strings.TrimSpace(rawGit(t, dir, "rev-parse", "HEAD"))
}

func branchTip(t *testing.T, dir string) string {
	return strings.TrimSpace(rawGit(t, dir, "rev-parse", "refs/heads/"+reviveBranch))
}

func reviveInput(held string) ReviveInput {
	return ReviveInput{RepoDir: held, WorktreePath: held, Branch: reviveBranch, MoveID: testMoveID, Tip: ""}
}

func TestReviveWorktree_should_FastForwardInPlaceAndKeepUntrackedFiles_When_BranchIsBehind(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	require.NoError(t, os.WriteFile(filepath.Join(held, ".git", "info", "exclude"), []byte("node_modules.txt\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(held, "node_modules.txt"), []byte("kept"), 0o600))

	old, err := r.g.InspectHeldWorktree(ctx, held, reviveBranch)
	require.NoError(t, err)
	require.Equal(t, r.tipA, old)
	in := reviveInput(held)
	in.Tip = r.tipB
	require.NoError(t, r.g.ReviveWorktree(ctx, in, old))

	require.Equal(t, string(r.tipB), head(t, held))
	require.Equal(t, string(r.tipB), branchTip(t, held), "the branch moved with the worktree")
	require.Equal(t, reviveBranch, strings.TrimSpace(rawGit(t, held, "rev-parse", "--abbrev-ref", "HEAD")), "re-attached, not detached")
	require.FileExists(t, filepath.Join(held, "node_modules.txt"))
}

func TestReviveWorktree_should_LeaveTheOldCopyUntouched_When_LocalBranchDiverged(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	require.NoError(t, os.WriteFile(filepath.Join(held, "local.txt"), []byte("z"), 0o600))
	rawGit(t, held, "add", "local.txt")
	rawGit(t, held, "commit", "-q", "-m", "local only")
	local := head(t, held)

	old, err := r.g.InspectHeldWorktree(ctx, held, reviveBranch)
	require.NoError(t, err)
	in := reviveInput(held)
	in.Tip = r.tipB
	err = r.g.ReviveWorktree(ctx, in, old)

	require.ErrorIs(t, err, ErrStaleTipDiverged)
	require.Equal(t, local, head(t, held))
	require.Equal(t, local, branchTip(t, held))
	require.Equal(t, reviveBranch, strings.TrimSpace(rawGit(t, held, "rev-parse", "--abbrev-ref", "HEAD")))
	require.FileExists(t, filepath.Join(held, "local.txt"))
}

func TestReviveWorktree_should_RestoreTheOldTip_When_TheTipDiffersFromTheManifest(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)

	old, err := r.g.InspectHeldWorktree(ctx, held, reviveBranch)
	require.NoError(t, err)
	in := reviveInput(held)
	in.Tip = backend.CommitSHA(strings.Repeat("0", 40)) // the manifest names a tip the fetched ref does not carry
	err = r.g.ReviveWorktree(ctx, in, old)

	require.ErrorIs(t, err, ErrTipMismatch)
	require.Equal(t, string(r.tipA), head(t, held), "the worktree is back at the old tip")
	require.Equal(t, string(r.tipA), branchTip(t, held), "and so is the branch the fetch had advanced")
	require.Empty(t, strings.TrimSpace(rawGit(t, held, "status", "--porcelain")))
}

func TestRestoreWorktree_should_PutBranchAndWorktreeBack_And_BeIdempotent(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	in := reviveInput(held)
	in.Tip = r.tipB
	require.NoError(t, r.g.ReviveWorktree(ctx, in, r.tipA))
	require.Equal(t, string(r.tipB), head(t, held))

	require.NoError(t, r.g.RestoreWorktree(ctx, held, reviveBranch, r.tipA))
	require.Equal(t, string(r.tipA), head(t, held))
	require.Equal(t, string(r.tipA), branchTip(t, held))
	require.NoError(t, r.g.RestoreWorktree(ctx, held, reviveBranch, r.tipA), "a second restore changes nothing")
	require.Equal(t, string(r.tipA), head(t, held))
}

func TestInspectHeldWorktree_should_Refuse_When_DirtyOrOnAnotherBranch(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)

	require.NoError(t, os.WriteFile(filepath.Join(held, "wip.txt"), []byte("wip"), 0o600))
	_, err = r.g.InspectHeldWorktree(ctx, held, reviveBranch)
	require.ErrorIs(t, err, ErrWorktreeNotClean)
	require.NoError(t, os.Remove(filepath.Join(held, "wip.txt")))

	_, err = r.g.InspectHeldWorktree(ctx, held, "claudesquad/other")
	require.ErrorIs(t, err, ErrWorktreeOnOtherBranch)

	rawGit(t, held, "checkout", "-q", "--detach")
	_, err = r.g.InspectHeldWorktree(ctx, held, reviveBranch)
	require.ErrorIs(t, err, ErrWorktreeOnOtherBranch)
}

func TestRollbackWorktree_should_RestoreOnlyWhileTheWorktreeIsUntouchedSinceTheRevival(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	in := reviveInput(held)
	in.Tip = r.tipB
	require.NoError(t, r.g.ReviveWorktree(ctx, in, r.tipA))

	// A hand edit after the revival: rolling back would discard it, so nothing changes.
	require.NoError(t, os.WriteFile(filepath.Join(held, "edit.txt"), []byte("mine"), 0o600))
	err = r.g.RollbackWorktree(ctx, held, reviveBranch, r.tipA, r.tipB)
	require.ErrorIs(t, err, ErrWorktreeNotClean)
	require.Equal(t, string(r.tipB), head(t, held))
	require.NoError(t, os.Remove(filepath.Join(held, "edit.txt")))

	// A commit after the revival: the worktree is at neither tip.
	require.NoError(t, os.WriteFile(filepath.Join(held, "later.txt"), []byte("later"), 0o600))
	rawGit(t, held, "add", "later.txt")
	rawGit(t, held, "commit", "-q", "-m", "later")
	later := head(t, held)
	err = r.g.RollbackWorktree(ctx, held, reviveBranch, r.tipA, r.tipB)
	require.ErrorIs(t, err, ErrWorktreeMoved)
	require.Equal(t, later, head(t, held), "later commits are not rewound")
}

func TestRollbackWorktree_should_RestoreTheOldTip_When_TheWorktreeIsAtTheRevivedTip(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	ctx := context.Background()
	_, err := r.g.PublishRef(ctx, r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	in := reviveInput(held)
	in.Tip = r.tipB
	require.NoError(t, r.g.ReviveWorktree(ctx, in, r.tipA))

	require.NoError(t, r.g.RollbackWorktree(ctx, held, reviveBranch, r.tipA, r.tipB))

	require.Equal(t, string(r.tipA), head(t, held))
	require.Equal(t, string(r.tipA), branchTip(t, held))
	require.NoError(t, r.g.RollbackWorktree(ctx, held, reviveBranch, r.tipA, r.tipB), "idempotent at the old tip")
}

// cancelAfterSwitch cancels the request context once the branch switch has landed, so the next git
// call fails with the cancellation and the compensating restore must still run.
type cancelAfterSwitch struct {
	backend.Backend
	cancel context.CancelFunc
}

func (c cancelAfterSwitch) SwitchBranch(ctx context.Context, loc backend.RepoLocation, req backend.SwitchRequest) error {
	err := c.Backend.SwitchBranch(ctx, loc, req)
	c.cancel()
	return err
}

func TestReviveWorktree_should_StillRestoreTheOldTip_When_TheRequestIsCancelledMidRevival(t *testing.T) {
	t.Parallel()
	r := newRig(t, reviveBranch)
	_, err := r.g.PublishRef(context.Background(), r.work, testMoveID, r.tipB)
	require.NoError(t, err)
	held := heldClone(t, r)
	old, err := r.g.InspectHeldWorktree(context.Background(), held, reviveBranch)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g := &Git{Backend: cancelAfterSwitch{Backend: r.g.Backend, cancel: cancel}, Scanner: r.scanner}
	err = g.ReviveWorktree(ctx, reviveInput(held), old)

	require.Error(t, err)
	require.Equal(t, string(r.tipA), head(t, held), "the worktree is back at the old tip despite the cancelled request")
	require.Equal(t, string(r.tipA), branchTip(t, held))
}
