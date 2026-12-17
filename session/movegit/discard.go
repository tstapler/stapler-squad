package movegit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// fetchMarkerSuffix names the record FetchIntoWorktree leaves beside the worktree so an abort
// can undo the fetch knowing only the worktree path.
const fetchMarkerSuffix = ".move-fetch"

// movedWorktreePrefix guards removal: only directories the move named are ever deleted.
const movedWorktreePrefix = "move-"

type fetchMarker struct {
	RepoDir string `json:"repo_dir"`
	Branch  string `json:"branch"`
	// MoveID ties the record to the move that wrote it, so a leftover of an earlier move is never acted on.
	MoveID string `json:"move_id"`
	// CreatedBranch is true when the move, not the user, made the local branch.
	CreatedBranch bool `json:"created_branch"`
}

func markerPath(worktree string) string { return worktree + fetchMarkerSuffix }

func readMarker(worktree string) (fetchMarker, bool) {
	raw, err := os.ReadFile(markerPath(worktree))
	if err != nil {
		return fetchMarker{}, false
	}
	var m fetchMarker
	if json.Unmarshal(raw, &m) != nil || m.RepoDir == "" {
		return fetchMarker{}, false
	}
	return m, true
}

func writeMarker(worktree string, m fetchMarker) error {
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(worktree), 0o700); err != nil {
		return fmt.Errorf("movegit: record fetch: %w", err)
	}
	if err := os.WriteFile(markerPath(worktree), raw, 0o600); err != nil {
		return fmt.Errorf("movegit: record fetch: %w", err)
	}
	return nil
}

// samePath compares paths through symlinks in the parent, since the leaf may not exist.
func samePath(a, b string) bool {
	norm := func(p string) string {
		p = filepath.Clean(p)
		if dir, err := filepath.EvalSymlinks(filepath.Dir(p)); err == nil {
			return filepath.Join(dir, filepath.Base(p))
		}
		return p
	}
	return norm(a) == norm(b)
}

// clearWorktree removes a worktree at path, its git registration and any stale directory, so a
// retry or abort leaves nothing behind. It is idempotent.
func (g *Git) clearWorktree(ctx context.Context, repo backend.RepoLocation, path string) error {
	// Drops registrations whose directory is already gone ("missing but already registered").
	if err := g.Backend.PruneWorktrees(ctx, repo); err != nil {
		return fmt.Errorf("movegit: prune worktrees: %w", err)
	}
	wts, err := g.Backend.ListWorktrees(ctx, repo)
	if err != nil {
		return fmt.Errorf("movegit: list worktrees: %w", err)
	}
	for _, wt := range wts {
		if samePath(string(wt.Path), path) {
			if err := g.Backend.RemoveWorktree(ctx, repo, backend.RemoveWorktreeRequest{Path: wt.Path, Force: true}); err != nil {
				return fmt.Errorf("movegit: remove leftover worktree: %w", err)
			}
		}
	}
	if _, err := os.Lstat(path); err == nil {
		if !strings.HasPrefix(filepath.Base(path), movedWorktreePrefix) {
			return fmt.Errorf("movegit: %s exists and is not a move worktree", path)
		}
		if err := os.RemoveAll(path); err != nil {
			return fmt.Errorf("movegit: remove leftover directory: %w", err)
		}
	}
	return nil
}

// DiscardFetched undoes FetchIntoWorktree for an aborted move: the worktree directory, its
// registration, and the branch when the move created it and nothing else has it checked out.
// With no record of this move's fetch at worktree (a stale record of an earlier move counts as none) it does nothing. It is idempotent.
func (g *Git) DiscardFetched(ctx context.Context, worktree string, id movespec.MoveID) error {
	m, ok := readMarker(worktree)
	if !ok || m.MoveID != string(id) {
		return nil
	}
	repo := localLoc(m.RepoDir)
	if err := g.clearWorktree(ctx, repo, worktree); err != nil {
		return err
	}
	if m.CreatedBranch {
		if err := g.deleteBranchIfFree(ctx, repo, m.Branch); err != nil {
			return err
		}
	}
	if err := os.Remove(markerPath(worktree)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("movegit: remove fetch record: %w", err)
	}
	return nil
}

func (g *Git) deleteBranchIfFree(ctx context.Context, repo backend.RepoLocation, branch string) error {
	ref := backend.RefName("refs/heads/" + branch)
	wts, err := g.Backend.ListWorktrees(ctx, repo)
	if err != nil {
		return fmt.Errorf("movegit: list worktrees: %w", err)
	}
	for _, wt := range wts {
		if wt.Branch == ref {
			return nil
		}
	}
	exists, err := g.Backend.RefExists(ctx, repo, ref)
	if err != nil || !exists {
		return err
	}
	if err := g.Backend.DeleteBranch(ctx, repo, backend.DeleteBranchRequest{Name: backend.BranchName(branch), Force: true}); err != nil {
		return fmt.Errorf("movegit: delete branch %s: %w", branch, err)
	}
	return nil
}
