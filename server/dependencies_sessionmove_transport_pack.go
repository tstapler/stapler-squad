package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movebundle"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

// movePackOps is the slice of *movegit.Git the pack transports use.
type movePackOps interface {
	Haves(ctx context.Context, dir string) ([]backend.CommitSHA, error)
	BuildPack(ctx context.Context, dir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer) (git.MovePackResult, error)
}

var _ movePackOps = (*movegit.Git)(nil)

// packSides is the directory resolution both pack transports share: the source maps a session to
// its active directory, the target maps the request's repository to its clone.
type packSides struct {
	Ops         movePackOps
	SourceDir   func(uuid movespec.SessionUUID) (string, bool)
	TargetPaths func(req sessionmove.FetchRequest) (repoDir, worktree string, err error)
}

// advertiseHaves lists the tips the target already has for the request's repository. A repository
// it cannot find yields none, so the source sends the full history; the other prepare checks
// already refuse an unknown repository.
func (p packSides) advertiseHaves(ctx context.Context, req sessionmove.PrepareRequest) []string {
	repoDir, _, err := p.TargetPaths(sessionmove.FetchRequest{
		MoveID: req.MoveID, SessionUUID: req.SessionUUID, Branch: req.Branch, RepoOwner: req.RepoOwner, RepoName: req.RepoName,
	})
	if err != nil {
		return nil
	}
	haves, err := p.Ops.Haves(ctx, repoDir)
	if err != nil {
		return nil
	}
	out := make([]string, len(haves))
	for i, h := range haves {
		out[i] = string(h)
	}
	return out
}

// writePack builds the pack of tip minus the target's advertised tips into out (created 0600,
// truncating an earlier attempt).
func (p packSides) writePack(ctx context.Context, in sessionmove.StageInput) error {
	dir, ok := p.SourceDir(in.SessionUUID)
	if !ok {
		return fmt.Errorf("%w: session %s", errMoveDirUnknown, in.SessionUUID)
	}
	f, err := os.OpenFile(in.PackOut, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) // #nosec G304 -- the service computes PackOut under its staging dir from a validated move id
	if err != nil {
		return fmt.Errorf("create pack file: %w", err)
	}
	haves := parseHaves(in.Offer.Haves)
	_, buildErr := p.Ops.BuildPack(ctx, dir, backend.CommitSHA(in.Tip), haves, f)
	if closeErr := f.Close(); buildErr == nil {
		buildErr = closeErr
	}
	if buildErr != nil {
		_ = os.Remove(in.PackOut)
		if errors.Is(buildErr, git.ErrPackTooLarge) {
			return fmt.Errorf("%w (the pack is over the transfer cap; use the origin transport for a repository this large)", buildErr)
		}
		return buildErr
	}
	return nil
}

// parseHaves keeps only well-formed 40-hex commit ids and caps the list.
func parseHaves(in []string) []backend.CommitSHA {
	var out []backend.CommitSHA
	for _, h := range in {
		if len(out) >= movegit.MaxAdvertisedHaves {
			break
		}
		if len(h) == 40 && isLowerHex(h) {
			out = append(out, backend.CommitSHA(h))
		}
	}
	return out
}

func isLowerHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// peerBundleTransport carries the pack as the move bundle's git_pack member, over the signed,
// resumable peer upload. It needs nothing the peer channel does not already provide.
type peerBundleTransport struct{ packSides }

func (peerBundleTransport) Name() string { return sessionmove.TransportPeerBundle }

func (t peerBundleTransport) Offer(ctx context.Context, in sessionmove.OfferInput) sessionmove.TransportOffer {
	return sessionmove.TransportOffer{Available: true, Haves: t.advertiseHaves(ctx, in.Request)}
}

func (peerBundleTransport) Usable(context.Context, sessionmove.TransportOffer) error { return nil }

func (t peerBundleTransport) Stage(ctx context.Context, in sessionmove.StageInput) (sessionmove.StageResult, error) {
	if err := t.writePack(ctx, in); err != nil {
		return sessionmove.StageResult{}, err
	}
	return sessionmove.StageResult{PackInBundle: true}, nil
}

func (peerBundleTransport) Unstage(context.Context, movespec.MoveID) error { return nil }

func (peerBundleTransport) PackPath(in sessionmove.LandInput) (string, error) {
	p, ok := in.Extracted.Path(movebundle.KindGitPack)
	if !ok {
		return "", errors.New("the bundle carries no git_pack member")
	}
	return p, nil
}

var _ sessionmove.CodeTransport = peerBundleTransport{}
