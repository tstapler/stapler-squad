package movegit

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// Errors for reviving a held worktree.
var (
	ErrWorktreeOnOtherBranch = errors.New("movegit: held worktree is not on the session branch")
	ErrWorktreeNotClean      = errors.New("movegit: held worktree has uncommitted changes")
	ErrWorktreeMoved         = errors.New("movegit: held worktree is neither at its old tip nor at the revived tip")
)

// ReviveInput describes fast-forwarding the worktree that still holds the archived copy of a
// session to the tip a return move carries.
type ReviveInput struct {
	RepoDir      string // the clone the branch lives in
	WorktreePath string // the held worktree
	Branch       string
	MoveID       movespec.MoveID
	Tip          backend.CommitSHA // from the manifest
	// PackPath, when set, is a receiver-staged git pack of the tip carried over the peer channel;
	// the branch is then landed from it instead of being fetched from the remote.
	PackPath string
}

// InspectHeldWorktree returns the tip of a held worktree after checking that it is attached to
// branch and clean, so replacing it loses nothing a git operation cannot put back.
func (g *Git) InspectHeldWorktree(ctx context.Context, worktree, branch string) (backend.CommitSHA, error) {
	if err := movespec.ValidateBranchName(branch); err != nil {
		return "", err
	}
	loc := localLoc(worktree)
	cur, err := g.Backend.CurrentBranch(ctx, loc)
	if err != nil || string(cur) != branch {
		return "", fmt.Errorf("%w: want %s", ErrWorktreeOnOtherBranch, branch)
	}
	st, err := g.Backend.Status(ctx, loc, backend.IntentDestructive)
	if err != nil {
		return "", fmt.Errorf("movegit: status of held worktree: %w", err)
	}
	if st.Dirty() {
		return "", ErrWorktreeNotClean
	}
	tip, err := g.Backend.ResolveRef(ctx, loc, "HEAD")
	if err != nil {
		return "", fmt.Errorf("movegit: resolve held worktree HEAD: %w", err)
	}
	return tip, nil
}

// ReviveWorktree fast-forwards the held worktree to in.Tip in place. The branch is released from
// the worktree first (a checked-out branch cannot be fetched into), then fast-forwarded without
// force, then re-attached. A diverged branch is ErrStaleTipDiverged. Any failure puts the
// worktree and the branch back at oldTip, so the caller sees either the new tip or the old copy.
func (g *Git) ReviveWorktree(ctx context.Context, in ReviveInput, oldTip backend.CommitSHA) error {
	if err := movespec.ValidateBranchName(in.Branch); err != nil {
		return err
	}
	wt := localLoc(in.WorktreePath)
	if err := g.Backend.CheckoutCommit(ctx, wt, oldTip); err != nil {
		return fmt.Errorf("movegit: release branch from held worktree: %w", err)
	}
	fetch := FetchInput(in)
	err := g.prepareBranch(ctx, localLoc(in.RepoDir), fetch, backend.RefName("refs/heads/"+in.Branch))
	if err == nil {
		err = g.Backend.SwitchBranch(ctx, wt, backend.SwitchRequest{Branch: backend.BranchName(in.Branch)})
	}
	if err == nil {
		err = g.verifyCheckout(ctx, fetch)
	}
	if err != nil {
		// The failure may be this ctx's cancellation; the restore must still run.
		if rerr := g.RestoreWorktree(context.WithoutCancel(ctx), in.WorktreePath, in.Branch, oldTip); rerr != nil {
			return errors.Join(err, fmt.Errorf("restore held worktree: %w", rerr))
		}
		return err
	}
	return nil
}

// RollbackWorktree undoes a finished revival. Unlike RestoreWorktree it first checks the worktree
// is clean and still at oldTip or newTip, so commits or edits made since the revival are never
// discarded; it returns ErrWorktreeNotClean or ErrWorktreeMoved and changes nothing otherwise.
func (g *Git) RollbackWorktree(ctx context.Context, worktree, branch string, oldTip, newTip backend.CommitSHA) error {
	wt := localLoc(worktree)
	head, err := g.Backend.ResolveRef(ctx, wt, "HEAD")
	if err != nil {
		return fmt.Errorf("movegit: resolve HEAD: %w", err)
	}
	if head != oldTip && head != newTip {
		return fmt.Errorf("%w: at %s", ErrWorktreeMoved, head)
	}
	st, err := g.Backend.Status(ctx, wt, backend.IntentDestructive)
	if err != nil {
		return fmt.Errorf("movegit: status of held worktree: %w", err)
	}
	if st.Dirty() {
		return ErrWorktreeNotClean
	}
	return g.RestoreWorktree(ctx, worktree, branch, oldTip)
}

// RestoreWorktree puts a held worktree and its branch back at oldTip. It is idempotent and does
// nothing destructive when the worktree is already attached to the branch at oldTip.
func (g *Git) RestoreWorktree(ctx context.Context, worktree, branch string, oldTip backend.CommitSHA) error {
	if err := movespec.ValidateBranchName(branch); err != nil {
		return err
	}
	wt := localLoc(worktree)
	if cur, err := g.Backend.CurrentBranch(ctx, wt); err != nil || string(cur) != branch {
		if err := g.Backend.SwitchBranch(ctx, wt, backend.SwitchRequest{Branch: backend.BranchName(branch)}); err != nil {
			return fmt.Errorf("movegit: re-attach branch: %w", err)
		}
	}
	head, err := g.Backend.ResolveRef(ctx, wt, "HEAD")
	if err != nil {
		return fmt.Errorf("movegit: resolve HEAD: %w", err)
	}
	if head == oldTip {
		return nil
	}
	if err := g.Backend.Reset(ctx, wt, backend.ResetRequest{Mode: backend.ResetHard, Target: backend.RefName(oldTip)}); err != nil {
		return fmt.Errorf("movegit: reset branch to %s: %w", oldTip, err)
	}
	return nil
}
