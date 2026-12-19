// Package movegit is the branch-transport half of a session move: it finds every
// git blocker before the pane stops, commits and publishes the branch tip to a
// dedicated create-only ref on origin, and on the target fetches that ref into a
// new worktree and verifies the tip. It never pushes the session branch name and
// never forces. Everything goes through the git backend router; the secret scan
// and the ignored-file listing are consumer-side ports wired at the composition root.
package movegit

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// Errors.
var (
	ErrSecretInCommitSet = errors.New("movegit: secret in commit set")
	ErrTipMismatch       = errors.New("movegit: fetched tip does not match manifest")
	ErrStaleTipDiverged  = errors.New("movegit: local branch diverged from incoming tip")
	ErrWorktreeDirty     = errors.New("movegit: worktree not clean after checkout")
)

// DefaultRemote is the branch transport remote.
const DefaultRemote backend.RemoteName = "origin"

// SecretScanner scans exactly the files the quiesce commit would stage and returns
// the offending relative paths, never contents or matched text.
type SecretScanner interface {
	ScanFiles(ctx context.Context, root string, relPaths []string) (flagged []string, err error)
}

// IgnoredLister names the git-ignored files under root (relative, '/' separated).
type IgnoredLister func(ctx context.Context, root string) ([]string, error)

// SubmoduleProbe reports whether the repo has submodules and whether any has
// commits not present on its remote.
type SubmoduleProbe func(ctx context.Context, root string) (present, unpushed bool, err error)

// Git is the branch-transport service.
type Git struct {
	Backend    backend.Backend
	Remote     backend.RemoteName // zero means DefaultRemote
	Scanner    SecretScanner
	Ignored    IgnoredLister  // optional
	Submodules SubmoduleProbe // optional
	// RemoteTimeout bounds each network operation (publish, fetch, cleanup, the preflight
	// probe), which may chain several git calls; zero means DefaultRemoteTimeout.
	RemoteTimeout time.Duration
	// MaxPackBytes caps a peer-carried pack; zero means DefaultMaxPackBytes.
	MaxPackBytes int64
}

// DefaultRemoteTimeout bounds a push, fetch or ls-remote. The move engine drives on a context
// nobody can cancel, so without it a credential helper that waits for a browser login (as on
// a dev workspace with no GitHub auth) would hold the move in TRANSFERRING forever.
const DefaultRemoteTimeout = 2 * time.Minute

// probeCleanupFloor keeps the probe's cleanup from inheriting a tiny RemoteTimeout.
const probeCleanupFloor = 30 * time.Second

// failedProbeCleanupBudget caps the best-effort probe cleanup after the probe push itself failed.
const failedProbeCleanupBudget = 10 * time.Second

func (g *Git) remoteTimeout() time.Duration {
	if g.RemoteTimeout > 0 {
		return g.RemoteTimeout
	}
	return DefaultRemoteTimeout
}

func (g *Git) remoteCtx(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, g.remoteTimeout())
}

// timedOut labels err with the budget when ctx expired, so a killed git ("signal: terminated")
// reads as a timeout and callers can errors.Is it against context.DeadlineExceeded.
func (g *Git) timedOut(ctx context.Context, err error) error {
	if err == nil || !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return err
	}
	return fmt.Errorf("remote git call exceeded %s: %w: %w", g.remoteTimeout(), ctx.Err(), err)
}

func (g *Git) remote() backend.RemoteName {
	if g.Remote == "" {
		return DefaultRemote
	}
	return g.Remote
}

func localLoc(dir string) backend.RepoLocation { return backend.Local{Root: backend.RepoRoot(dir)} }

// MoveRef is the dedicated ref for one move: refs/ssq/moves/<move_id>.
func MoveRef(id movespec.MoveID) backend.RefName {
	return backend.RefName("refs/ssq/moves/" + id.String())
}

// commitSet is the set a quiesce commit would stage: tracked changes plus untracked
// non-ignored files, as repo-relative paths.
func (g *Git) commitSet(ctx context.Context, dir string) ([]string, error) {
	st, err := g.Backend.Status(ctx, localLoc(dir), backend.IntentDestructive)
	if err != nil {
		return nil, fmt.Errorf("movegit: status: %w", err)
	}
	var paths []string
	for _, f := range st.Files {
		if f.Ignored || f.SubmoduleDir {
			continue
		}
		paths = append(paths, string(f.Path))
	}
	return paths, nil
}

func (g *Git) scanCommitSet(ctx context.Context, dir string) ([]string, error) {
	paths, err := g.commitSet(ctx, dir)
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	flagged, err := g.Scanner.ScanFiles(ctx, dir, paths)
	if err != nil {
		return nil, fmt.Errorf("movegit: secret scan: %w", err)
	}
	return flagged, nil
}

// CommitInput describes the quiesce commit.
type CommitInput struct {
	Dir     string
	Message string
	// AllowSecrets is the explicit per-move override; the caller records it in the audit row.
	AllowSecrets bool
}

// CommitResult is the commit outcome.
type CommitResult struct {
	Tip       backend.CommitSHA
	Committed bool
}

// CommitDirty re-scans the commit set, then stages and commits everything. A clean
// tree is a success that commits nothing. A secret aborts before anything is staged.
func (g *Git) CommitDirty(ctx context.Context, in CommitInput) (CommitResult, error) {
	if !in.AllowSecrets {
		flagged, err := g.scanCommitSet(ctx, in.Dir)
		if err != nil {
			return CommitResult{}, err
		}
		if len(flagged) > 0 {
			return CommitResult{}, fmt.Errorf("%w: %v", ErrSecretInCommitSet, flagged)
		}
	}
	loc := localLoc(in.Dir)
	st, err := g.Backend.Status(ctx, loc, backend.IntentDestructive)
	if err != nil {
		return CommitResult{}, fmt.Errorf("movegit: status: %w", err)
	}
	committed := false
	if st.Dirty() {
		if err := g.Backend.Add(ctx, loc, backend.AddRequest{All: true}); err != nil {
			return CommitResult{}, fmt.Errorf("movegit: stage: %w", err)
		}
		if err := g.Backend.Commit(ctx, loc, backend.CommitRequest{Message: in.Message}); err != nil && !errors.Is(err, backend.ErrNothingToCommit) {
			return CommitResult{}, fmt.Errorf("movegit: commit: %w", err)
		} else if err == nil {
			committed = true
		}
	}
	tip, err := g.Backend.ResolveRef(ctx, loc, "HEAD")
	if err != nil {
		return CommitResult{}, fmt.Errorf("movegit: resolve HEAD: %w", err)
	}
	return CommitResult{Tip: tip, Committed: committed}, nil
}
