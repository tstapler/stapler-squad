package git

import (
	"context"
	"errors"
	"fmt"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

// ErrRefExists means a create-only ref push found the ref already present on the
// remote; the remote is unchanged.
var ErrRefExists = errors.New("git: remote ref already exists")

// MoveRefPrefix is the namespace of the dedicated refs a session move publishes.
const MoveRefPrefix = "refs/ssq/moves/"

// PushRef publishes commit tip to the remote ref `ref` without moving an existing
// ref: the push is create-only. Pushing the same tip again is a no-op success; a
// different tip yields ErrRefExists and the remote ref stays as it was. The call
// honours ctx, so an unreachable remote returns within the caller's deadline.
func PushRef(ctx context.Context, be backend.Backend, loc backend.RepoLocation, remote backend.RemoteName, ref backend.RefName, tip backend.CommitSHA) error {
	existing, err := ListRemoteRef(ctx, be, loc, remote, ref)
	if err != nil {
		return fmt.Errorf("git: check remote ref before push: %w", err)
	}
	if len(existing) > 0 {
		if existing[0].SHA == tip {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrRefExists, ref)
	}
	pushErr := be.Push(ctx, loc, backend.PushRequest{Remote: remote, Source: tip, Dest: ref, CreateOnly: true})
	if pushErr == nil {
		return nil
	}
	// A concurrent creator can win between the check and the push; report it as
	// the existing-ref outcome rather than an opaque git failure.
	if after, listErr := ListRemoteRef(ctx, be, loc, remote, ref); listErr == nil && len(after) > 0 {
		if after[0].SHA == tip {
			return nil
		}
		return fmt.Errorf("%w: %s", ErrRefExists, ref)
	}
	return fmt.Errorf("git: push ref %s: %w", ref, pushErr)
}

// FetchRef fetches the remote ref `ref` into the local ref `dest` (never forced).
func FetchRef(ctx context.Context, be backend.Backend, loc backend.RepoLocation, remote backend.RemoteName, ref, dest backend.RefName) error {
	if err := be.Fetch(ctx, loc, backend.FetchRequest{Remote: remote, Branch: backend.BranchName(ref), Dest: dest}); err != nil {
		return fmt.Errorf("git: fetch ref %s: %w", ref, err)
	}
	return nil
}

// DeleteRemoteRef removes a remote ref. An absent ref is a success, so cleanup can be retried.
func DeleteRemoteRef(ctx context.Context, be backend.Backend, loc backend.RepoLocation, remote backend.RemoteName, ref backend.RefName) error {
	existing, err := ListRemoteRef(ctx, be, loc, remote, ref)
	if err != nil {
		return fmt.Errorf("git: check remote ref before delete: %w", err)
	}
	if len(existing) == 0 {
		return nil
	}
	if err := be.Push(ctx, loc, backend.PushRequest{Remote: remote, Dest: ref, Delete: true}); err != nil {
		return fmt.Errorf("git: delete remote ref %s: %w", ref, err)
	}
	return nil
}

// ListRemoteRef lists the remote refs matching pattern (a full ref name or glob),
// equal to `git ls-remote <remote> <pattern>`.
func ListRemoteRef(ctx context.Context, be backend.Backend, loc backend.RepoLocation, remote backend.RemoteName, pattern backend.RefName) ([]backend.RemoteRef, error) {
	refs, err := be.ListRemote(ctx, loc, backend.ListRemoteRequest{Remote: remote, Pattern: backend.RefPattern(pattern)})
	if err != nil {
		return nil, fmt.Errorf("git: list remote refs %s: %w", pattern, err)
	}
	return refs, nil
}
