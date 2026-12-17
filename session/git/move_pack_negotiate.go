package git

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

var errWriteDest = errors.New("git: write pack to destination")

// errNegotiationUnavailable means this build has no stream transport (built with -tags ssqstock).
var errNegotiationUnavailable = errors.New("git: pack negotiation needs the go-git fork's stream transport")

// negotiator produces the pack of tip minus haves into w and returns the bytes written.
type negotiator func(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer) (int64, error)

// BuildMovePackNegotiated writes the pack of tip minus what the target advertised, through git's
// upload-pack exchange (want tip, have the target's tips, done) served in memory by the go-git
// fork. If that exchange fails for any reason other than the size cap or cancellation, it builds
// the pack with BuildMovePack and records why in MovePackResult.FallbackReason. Build with
// -tags ssqstock to skip negotiation entirely.
func BuildMovePackNegotiated(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer, maxBytes int64) (MovePackResult, error) {
	return buildMovePackNegotiated(ctx, repoDir, tip, haves, w, maxBytes, negotiatePack)
}

func buildMovePackNegotiated(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer, maxBytes int64, negotiate negotiator) (MovePackResult, error) {
	res, err := negotiateToWriter(ctx, repoDir, tip, haves, w, maxBytes, negotiate)
	if err == nil {
		return res, nil
	}
	if errors.Is(err, ErrPackTooLarge) || errors.Is(err, errWriteDest) || ctx.Err() != nil {
		return MovePackResult{}, err
	}
	if !errors.Is(err, errNegotiationUnavailable) {
		log.WarningLog().Printf("[BuildMovePackNegotiated] negotiation failed, building the pack directly: %v", err)
	}
	res, err2 := BuildMovePack(ctx, repoDir, tip, haves, w, maxBytes)
	res.FallbackReason = err.Error()
	return res, err2
}

// negotiateToWriter spools the negotiated pack to a temporary file first, so a failure part way
// through leaves w untouched for the fallback to fill.
func negotiateToWriter(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer, maxBytes int64, negotiate negotiator) (MovePackResult, error) {
	spool, err := os.CreateTemp("", "ssq-move-pack-*")
	if err != nil {
		return MovePackResult{}, fmt.Errorf("git: spool negotiated pack: %w", err)
	}
	defer func() { _ = spool.Close(); _ = os.Remove(spool.Name()) }()
	cw := &cappedWriter{w: spool, max: maxBytes}
	if _, err := negotiate(ctx, repoDir, tip, haves, cw); err != nil {
		return MovePackResult{}, err
	}
	var hdr [12]byte
	if _, err := spool.ReadAt(hdr[:], 0); err != nil || string(hdr[:4]) != "PACK" {
		return MovePackResult{}, errors.New("git: negotiation returned no packfile")
	}
	if err := verifyPackTrailer(spool, cw.n); err != nil {
		return MovePackResult{}, err
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return MovePackResult{}, err
	}
	if _, err := io.Copy(w, spool); err != nil {
		return MovePackResult{}, fmt.Errorf("%w: %w", errWriteDest, err)
	}
	return MovePackResult{Objects: int(binary.BigEndian.Uint32(hdr[8:12])), Bytes: cw.n, Haves: countKnownHaves(repoDir, haves), Negotiated: true}, nil
}

// verifyPackTrailer checks the pack's closing SHA-1 over everything before it, so a stream cut
// short is caught here and falls back instead of failing the move at landing.
func verifyPackTrailer(f *os.File, size int64) error {
	const trailer = sha1.Size
	if size < 12+trailer {
		return errors.New("git: negotiated pack is truncated")
	}
	h := sha1.New() // #nosec G401 -- git's own pack checksum, not a security boundary
	if _, err := io.Copy(h, io.NewSectionReader(f, 0, size-trailer)); err != nil {
		return fmt.Errorf("git: hash negotiated pack: %w", err)
	}
	want := make([]byte, trailer)
	if _, err := f.ReadAt(want, size-trailer); err != nil {
		return fmt.Errorf("git: read negotiated pack trailer: %w", err)
	}
	if !bytes.Equal(h.Sum(nil), want) {
		return errors.New("git: negotiated pack trailer does not match its content")
	}
	return nil
}

func countKnownHaves(repoDir string, haves []backend.CommitSHA) int {
	repo, err := OpenRepo(repoDir)
	if err != nil {
		return 0
	}
	n := 0
	for _, h := range haves {
		if _, err := repo.CommitObject(plumbing.NewHash(string(h))); err == nil {
			n++
		}
	}
	return n
}
