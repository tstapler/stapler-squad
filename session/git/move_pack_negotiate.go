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
	"path/filepath"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

var errWriteDest = errors.New("git: write pack to destination")

// errNegotiationUnavailable means this build has no stream transport (built with -tags ssqstock).
var errNegotiationUnavailable = errors.New("git: pack negotiation needs the go-git fork's stream transport")

// errNoPackfile means upload-pack answered but sent no packfile, e.g. it declined the want.
var errNoPackfile = errors.New("git: negotiation returned no packfile")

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
	switch {
	case errors.Is(err, errNegotiationUnavailable):
		// Expected in an -tags ssqstock build; nothing to log per move.
	case errors.Is(err, errNoPackfile):
		// upload-pack declined the want: the direct build answers it, so this is not a fault.
		log.InfoLog().Printf("[BuildMovePackNegotiated] upload-pack sent no pack, building the pack directly: %v", err)
	default:
		log.WarningLog().Printf("[BuildMovePackNegotiated] negotiation failed, building the pack directly: %v", err)
	}
	res, err2 := BuildMovePack(ctx, repoDir, tip, haves, w, maxBytes)
	res.FallbackReason = err.Error()
	return res, err2
}

// negotiateToWriter spools the negotiated pack to a temporary file first, so a failure part way
// through leaves w untouched for the fallback to fill. The spool lives in its own directory,
// removed on return, so a crash-free run leaves nothing in the temp dir.
//
// The spool is a second copy of the pack on disk next to wherever w writes it, so a move near the
// size cap (movegit.DefaultMaxPackBytes, 200 MiB) briefly needs twice that. Streaming straight to
// w is not possible: the trailer can only be verified once the whole pack has arrived, and a bad
// pack must leave w untouched for the fallback.
func negotiateToWriter(ctx context.Context, repoDir string, tip backend.CommitSHA, haves []backend.CommitSHA, w io.Writer, maxBytes int64, negotiate negotiator) (MovePackResult, error) {
	dir, err := os.MkdirTemp("", "ssq-move-pack-")
	if err != nil {
		return MovePackResult{}, fmt.Errorf("git: spool dir for negotiated pack: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	spool, err := os.Create(filepath.Join(dir, "negotiated.pack"))
	if err != nil {
		return MovePackResult{}, fmt.Errorf("git: spool negotiated pack: %w", err)
	}
	defer func() { _ = spool.Close() }()
	cw := &cappedWriter{w: spool, max: maxBytes}
	if _, err := negotiate(ctx, repoDir, tip, haves, cw); err != nil {
		return MovePackResult{}, err
	}
	var hdr [12]byte
	if _, err := spool.ReadAt(hdr[:], 0); err != nil || string(hdr[:4]) != "PACK" {
		return MovePackResult{}, errNoPackfile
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

// verifyPackTrailer checks the pack version (2 or 3, the versions git reads) and its closing SHA-1 over everything before it, so a stream cut
// short is caught here and falls back instead of failing the move at landing.
func verifyPackTrailer(f *os.File, size int64) error {
	const trailer = sha1.Size
	if size < 12+trailer {
		return errors.New("git: negotiated pack is truncated")
	}
	var ver [4]byte
	if _, err := f.ReadAt(ver[:], 4); err != nil {
		return fmt.Errorf("git: read negotiated pack version: %w", err)
	}
	if v := binary.BigEndian.Uint32(ver[:]); v != 2 && v != 3 {
		return fmt.Errorf("git: negotiated pack has unsupported version %d", v)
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
