package movegit

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// DefaultMaxPackBytes caps a peer-carried pack in both directions. It sits below the move bundle's
// 256 MiB compressed-total cap because a pack is already compressed and the bundle adds framing.
// Building a negotiated pack spools it once in a private temp dir before copying it out, so a move
// at this cap briefly needs about twice that in free disk (git.BuildMovePackNegotiated).
const DefaultMaxPackBytes int64 = 200 << 20

// MaxAdvertisedHaves bounds how many target tips the prepare reply advertises.
const MaxAdvertisedHaves = 256

// ErrPackNotRegular means the staged pack path is not a plain file.
var ErrPackNotRegular = errors.New("movegit: staged pack is not a regular file")

// ErrBranchCheckedOut means the branch the pack would move is checked out in a worktree, where
// moving it under the checkout would desync that worktree. git's own fetch refuses the same.
var ErrBranchCheckedOut = errors.New("movegit: target branch is checked out in a worktree")

func (g *Git) maxPackBytes() int64 {
	if g.MaxPackBytes > 0 {
		return g.MaxPackBytes
	}
	return DefaultMaxPackBytes
}

// Haves lists the tips the repository at dir already has, for the target to advertise.
func (g *Git) Haves(ctx context.Context, dir string) ([]backend.CommitSHA, error) {
	return git.ListMoveHaves(ctx, dir, MaxAdvertisedHaves)
}

// BuildPack writes the objects of tip that the advertised haves lack to w. With no usable have it
// writes the tip's full history. The haves go through a real upload-pack exchange; when that fails
// the pack is built directly (git.BuildMovePackNegotiated).
func (g *Git) BuildPack(ctx context.Context, dir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer) (git.MovePackResult, error) {
	res, err := git.BuildMovePackNegotiated(ctx, dir, tip, haves, w, g.maxPackBytes())
	if err != nil {
		return res, fmt.Errorf("movegit: build pack: %w", err)
	}
	return res, nil
}

// landPack stores the staged pack and points the local branch at in.Tip, never rewinding it.
// The branch ref moves only after the pack parsed, the tip commit is present and its history is
// complete down to this repository's own tips; a failed landing leaves only unreferenced objects.
func (g *Git) landPack(ctx context.Context, in FetchInput) error {
	f, err := openStagedPack(in.PackPath)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	ctx, cancel := g.remoteCtx(ctx)
	defer cancel()
	if err := g.refuseCheckedOut(ctx, in); err != nil {
		return err
	}
	haves, err := git.ListMoveHaves(ctx, in.RepoDir, MaxAdvertisedHaves)
	if err != nil {
		return fmt.Errorf("movegit: list local tips: %w", err)
	}
	discard, err := git.ApplyMovePack(ctx, in.RepoDir, f, git.MovePackLimits{MaxBytes: g.maxPackBytes()}, in.Tip, haves)
	if err != nil {
		return fmt.Errorf("movegit: apply pack: %w", g.timedOut(ctx, err))
	}
	if err := git.SetMoveBranch(in.RepoDir, in.Branch, in.Tip); err != nil {
		discard()
		if errors.Is(err, git.ErrMoveBranchDiverged) {
			return fmt.Errorf("%w: %v", ErrStaleTipDiverged, err)
		}
		return fmt.Errorf("movegit: set branch: %w", err)
	}
	return nil
}

func (g *Git) refuseCheckedOut(ctx context.Context, in FetchInput) error {
	wts, err := g.Backend.ListWorktrees(ctx, localLoc(in.RepoDir))
	if err != nil {
		return fmt.Errorf("movegit: list worktrees: %w", err)
	}
	want := backend.RefName("refs/heads/" + in.Branch)
	for _, wt := range wts {
		if wt.Branch == want {
			return fmt.Errorf("%w: %s at %s", ErrBranchCheckedOut, in.Branch, wt.Path)
		}
	}
	return nil
}

// openStagedPack opens exactly the named file inside its directory through os.Root, so a
// symlinked directory component or name cannot lead outside it, and refuses non-regular files.
func openStagedPack(path string) (*os.File, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, fmt.Errorf("movegit: open pack directory: %w", err)
	}
	defer func() { _ = root.Close() }()
	name := filepath.Base(path)
	st, err := root.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("movegit: stat staged pack: %w", err)
	}
	if !st.Mode().IsRegular() {
		return nil, ErrPackNotRegular
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("movegit: open staged pack: %w", err)
	}
	return f, nil
}
