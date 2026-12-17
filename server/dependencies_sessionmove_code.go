package server

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// moveCodeOps is the slice of *movegit.Git the code port uses.
type moveCodeOps interface {
	PublishRef(ctx context.Context, dir string, id movespec.MoveID, tip backend.CommitSHA) (backend.RefName, error)
	CleanupRef(ctx context.Context, dir string, id movespec.MoveID) error
	FetchIntoWorktree(ctx context.Context, in movegit.FetchInput) error
	DiscardFetched(ctx context.Context, worktree string, id movespec.MoveID) error
}

var _ moveCodeOps = (*movegit.Git)(nil)

// errMoveDirUnknown means the adapter cannot place a move's code on this host.
var errMoveDirUnknown = errors.New("sessionmove: no repository directory for this move")

// liveMoveCode is sessionmove.CodePort over movegit. Directory resolution is injected: the
// source maps a session or move to its active dir, the target computes the clone and worktree.
type liveMoveCode struct {
	Ops moveCodeOps
	// SourceDir returns the session's active directory on the source host.
	SourceDir func(uuid movespec.SessionUUID) (string, bool)
	// MoveDir returns the directory a move's ref was published from (cleanup may run after a restart).
	MoveDir func(ctx context.Context, id movespec.MoveID) (string, bool)
	// TargetPaths returns the target's clone and the new worktree path for a fetch.
	TargetPaths func(req sessionmove.FetchRequest) (repoDir, worktree string, err error)
	// FetchedWorktree returns the worktree path a fetch for the session lands in.
	FetchedWorktree func(uuid movespec.SessionUUID) string
}

func (c liveMoveCode) PublishRef(ctx context.Context, id movespec.MoveID, uuid movespec.SessionUUID, tip string) error {
	dir, ok := c.SourceDir(uuid)
	if !ok {
		return fmt.Errorf("%w: session %s", errMoveDirUnknown, uuid)
	}
	_, err := c.Ops.PublishRef(ctx, dir, id, backend.CommitSHA(tip))
	return err
}

func (c liveMoveCode) FetchIntoWorktree(ctx context.Context, req sessionmove.FetchRequest) (string, error) {
	repoDir, wt, err := c.TargetPaths(req)
	if err != nil {
		return "", err
	}
	err = c.Ops.FetchIntoWorktree(ctx, movegit.FetchInput{
		RepoDir: repoDir, WorktreePath: wt, Branch: req.Branch, MoveID: req.MoveID, Tip: backend.CommitSHA(req.Tip), PackPath: req.PackPath,
	})
	if err != nil {
		return "", err
	}
	return wt, nil
}

// DiscardFetched undoes an aborted fetch on the target; see sessionmove.FetchDiscarder.
func (c liveMoveCode) DiscardFetched(ctx context.Context, uuid movespec.SessionUUID, id movespec.MoveID) error {
	if c.FetchedWorktree == nil {
		return nil
	}
	return c.Ops.DiscardFetched(ctx, c.FetchedWorktree(uuid), id)
}

// CleanupRef is idempotent. An unknown directory is an error, not a no-op: the engine only asks
// once the move got far enough to publish, and reporting success would record a leaked ref as cleaned.
func (c liveMoveCode) CleanupRef(ctx context.Context, id movespec.MoveID) error {
	dir, ok := c.MoveDir(ctx, id)
	if !ok {
		return fmt.Errorf("%w: move %s", errMoveDirUnknown, id)
	}
	return c.Ops.CleanupRef(ctx, dir, id)
}

var (
	_ sessionmove.CodePort       = liveMoveCode{}
	_ sessionmove.FetchDiscarder = liveMoveCode{}
)
