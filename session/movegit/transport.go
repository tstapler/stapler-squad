package movegit

import (
	"context"
	"fmt"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// PublishRef pushes tip to the move's dedicated ref, create-only. Publishing the
// same tip twice is a success; a different tip under the same move id is an error.
func (g *Git) PublishRef(ctx context.Context, dir string, id movespec.MoveID, tip backend.CommitSHA) (backend.RefName, error) {
	ref := MoveRef(id)
	ctx, cancel := g.remoteCtx(ctx)
	defer cancel()
	if err := git.PushRef(ctx, g.Backend, localLoc(dir), g.remote(), ref, tip); err != nil {
		return "", fmt.Errorf("movegit: publish %s: %w", ref, g.timedOut(ctx, err))
	}
	return ref, nil
}

// CleanupRef deletes the move ref from the remote. It is idempotent and safe to
// retry; callers must not let a failure block the state change that triggered it.
func (g *Git) CleanupRef(ctx context.Context, dir string, id movespec.MoveID) error {
	ctx, cancel := g.remoteCtx(ctx)
	defer cancel()
	if err := git.DeleteRemoteRef(ctx, g.Backend, localLoc(dir), g.remote(), MoveRef(id)); err != nil {
		return fmt.Errorf("movegit: cleanup %s: %w", MoveRef(id), g.timedOut(ctx, err))
	}
	return nil
}

// FetchInput describes the target-side checkout.
type FetchInput struct {
	RepoDir      string // the target's clone of the repository
	WorktreePath string // computed by the target
	Branch       string
	MoveID       movespec.MoveID
	Tip          backend.CommitSHA // from the manifest
	// PackPath, when set, is a receiver-staged git pack of the tip carried over the peer channel;
	// the branch is then landed from it instead of being fetched from the remote.
	PackPath string
}

// FetchIntoWorktree fetches the move ref into the local branch and adds a worktree
// for it. A missing local branch is created; one already at the tip is reused; one
// strictly behind the tip is fast-forwarded; anything else is stale_tip_diverged.
// After checkout the tip is verified and the tree must be clean, otherwise the
// worktree is removed and an error returned.
func (g *Git) FetchIntoWorktree(ctx context.Context, in FetchInput) error {
	if err := movespec.ValidateBranchName(in.Branch); err != nil {
		return err
	}
	repo := localLoc(in.RepoDir)
	branchRef := backend.RefName("refs/heads/" + in.Branch)
	// An aborted earlier attempt of this move leaves its worktree behind; the path is derived from
	// the session, so a retry lands on the same one.
	if err := g.clearWorktree(ctx, repo, in.WorktreePath); err != nil {
		return err
	}
	preexisting, err := g.Backend.RefExists(ctx, repo, branchRef)
	if err != nil {
		return fmt.Errorf("movegit: check local branch: %w", err)
	}
	if err := g.prepareBranch(ctx, repo, in, branchRef); err != nil {
		return err
	}
	prior, _ := readMarker(in.WorktreePath)
	retry := prior.MoveID == string(in.MoveID) // only a retry of this move inherits its creation record
	if err := writeMarker(in.WorktreePath, fetchMarker{RepoDir: in.RepoDir, Branch: in.Branch, MoveID: string(in.MoveID), CreatedBranch: (retry && prior.CreatedBranch) || !preexisting}); err != nil {
		return err
	}
	wt := backend.WorktreePath(in.WorktreePath)
	if err := g.Backend.AddWorktreeForExistingBranch(ctx, repo, wt, backend.BranchName(in.Branch)); err != nil {
		return fmt.Errorf("movegit: add worktree: %w", err)
	}
	if err := g.verifyCheckout(ctx, in); err != nil {
		_ = g.Backend.RemoveWorktree(ctx, repo, backend.RemoveWorktreeRequest{Path: wt, Force: true})
		return err
	}
	return nil
}

func (g *Git) prepareBranch(ctx context.Context, repo backend.RepoLocation, in FetchInput, branchRef backend.RefName) error {
	exists, err := g.Backend.RefExists(ctx, repo, branchRef)
	if err != nil {
		return fmt.Errorf("movegit: check local branch: %w", err)
	}
	if exists {
		local, err := g.Backend.ResolveRef(ctx, repo, branchRef)
		if err != nil {
			return fmt.Errorf("movegit: resolve local branch: %w", err)
		}
		if local == in.Tip {
			return nil
		}
	}
	if in.PackPath != "" {
		return g.landPack(ctx, in)
	}
	// A fetch into refs/heads/<branch> is never forced: git creates it, or
	// fast-forwards it, or refuses a diverged one.
	fetchCtx, cancel := g.remoteCtx(ctx)
	defer cancel()
	if err := git.FetchRef(fetchCtx, g.Backend, repo, g.remote(), MoveRef(in.MoveID), branchRef); err != nil {
		if fetchCtx.Err() != nil {
			return fmt.Errorf("movegit: fetch move ref: %w", g.timedOut(fetchCtx, err))
		}
		if exists {
			return fmt.Errorf("%w: %v", ErrStaleTipDiverged, err)
		}
		return err
	}
	return nil
}

// VerifyTip checks the worktree HEAD equals the manifest tip.
func (g *Git) VerifyTip(ctx context.Context, worktree string, want backend.CommitSHA) error {
	got, err := g.Backend.ResolveRef(ctx, localLoc(worktree), "HEAD")
	if err != nil {
		return fmt.Errorf("movegit: resolve worktree HEAD: %w", err)
	}
	if got != want {
		return fmt.Errorf("%w: got %s want %s", ErrTipMismatch, got, want)
	}
	return nil
}

func (g *Git) verifyCheckout(ctx context.Context, in FetchInput) error {
	if err := g.VerifyTip(ctx, in.WorktreePath, in.Tip); err != nil {
		return err
	}
	st, err := g.Backend.Status(ctx, localLoc(in.WorktreePath), backend.IntentDestructive)
	if err != nil {
		return fmt.Errorf("movegit: status after checkout: %w", err)
	}
	if st.Dirty() {
		return ErrWorktreeDirty
	}
	return nil
}
