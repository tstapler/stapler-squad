package git

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

func mpPackSet(t *testing.T, pack []byte) []string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "x.pack")
	require.NoError(t, os.WriteFile(p, pack, 0o600))
	mpGit(t, dir, "index-pack", p)
	var set []string
	for _, l := range strings.Split(mpGit(t, dir, "verify-pack", "-v", p), "\n") {
		if f := strings.Fields(l); len(f) >= 5 && len(f[0]) == 40 {
			set = append(set, f[0])
		}
	}
	sort.Strings(set)
	return set
}

// mpRevListObjects is git's own answer to "objects of tip not reachable from have".
func mpRevListObjects(t *testing.T, repo string, tip backend.CommitSHA, haves ...backend.CommitSHA) []string {
	t.Helper()
	args := make([]string, 0, 3+len(haves))
	args = append(args, "rev-list", "--objects", string(tip))
	for _, h := range haves {
		args = append(args, "^"+string(h))
	}
	lines := strings.Split(mpGit(t, repo, args...), "\n")
	set := make([]string, 0, len(lines))
	for _, l := range lines {
		if f := strings.Fields(l); len(f) > 0 {
			set = append(set, f[0])
		}
	}
	sort.Strings(set)
	return set
}

func mpHistory(t *testing.T) (src string, base, mid, tip backend.CommitSHA) {
	t.Helper()
	src = mpRepo(t)
	base = mpCommit(t, src, "a.txt", strings.Repeat("base\n", 200))
	mid = mpCommit(t, src, "b.txt", "mid\n")
	mpGit(t, src, "checkout", "-q", "-b", "side", string(base))
	mpCommit(t, src, "s.txt", "side\n")
	mpGit(t, src, "checkout", "-q", "main")
	mpGit(t, src, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	tip = mpCommit(t, src, "c.txt", "tip\n")
	return src, base, mid, tip
}

func skipIfStock(t *testing.T) {
	t.Helper()
	if !negotiationAvailable {
		t.Skip("built with -tags ssqstock (stock go-git)")
	}
}

func TestBuildMovePackNegotiated_should_MatchGitRevList_When_TargetAdvertisesAnAncestor(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, base, _, tip := mpHistory(t)
	var pack bytes.Buffer
	res, err := BuildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30)
	require.NoError(t, err)

	assert.True(t, res.Negotiated, "fallback reason: %q", res.FallbackReason)
	assert.Equal(t, 1, res.Haves)
	got := mpPackSet(t, pack.Bytes())
	assert.Equal(t, mpRevListObjects(t, src, tip, base), got, "pack objects must equal git rev-list --objects tip ^have")
	assert.Equal(t, len(got), res.Objects)
	full := mpRevListObjects(t, src, tip)
	assert.Less(t, len(got), len(full), "the base history must not be re-sent")
}

func TestBuildMovePackNegotiated_should_SendFullHistory_When_HavesAreUnknownToTheSource(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, _, _, tip := mpHistory(t)
	var pack bytes.Buffer
	res, err := BuildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{backend.CommitSHA(strings.Repeat("1", 40))}, &pack, 1<<30)
	require.NoError(t, err)
	assert.True(t, res.Negotiated, "fallback reason: %q", res.FallbackReason)
	assert.Equal(t, 0, res.Haves)
	assert.Equal(t, mpRevListObjects(t, src, tip), mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_ProduceAPackTheTargetCanApply_When_ItHoldsTheBase(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, _, mid, tip := mpHistory(t)
	mpGit(t, src, "update-ref", "refs/heads/old", string(mid))
	dstRepo := mpRepo(t)
	mpGit(t, dstRepo, "fetch", "-q", src, "refs/heads/old:refs/heads/old")
	haves, err := ListMoveHaves(context.Background(), dstRepo, 16)
	require.NoError(t, err)

	var pack bytes.Buffer
	res, err := BuildMovePackNegotiated(context.Background(), src, tip, haves, &pack, 1<<30)
	require.NoError(t, err)
	require.True(t, res.Negotiated, res.FallbackReason)
	_, err = ApplyMovePack(context.Background(), dstRepo, bytes.NewReader(pack.Bytes()), MovePackLimits{MaxBytes: 1 << 30}, tip, haves)
	require.NoError(t, err)
	require.NoError(t, SetMoveBranch(dstRepo, "feat/x", tip))
	assert.Equal(t, string(tip), mpGit(t, dstRepo, "rev-parse", "refs/heads/feat/x"))
	mpGit(t, dstRepo, "fsck", "--strict")
}

func TestBuildMovePackNegotiated_should_FallBackWithoutCorruptingTheOutput_When_NegotiationFailsMidStream(t *testing.T) {
	t.Parallel()
	src, base, _, tip := mpHistory(t)
	failing := func(_ context.Context, _ string, _ backend.CommitSHA, _ []backend.CommitSHA, w io.Writer) (int64, error) {
		_, _ = w.Write([]byte("PACK-partial-garbage"))
		return 0, errors.New("peer stream reset")
	}
	var pack bytes.Buffer
	res, err := buildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30, failing)
	require.NoError(t, err)

	assert.False(t, res.Negotiated)
	assert.Contains(t, res.FallbackReason, "peer stream reset")
	assert.Equal(t, mpRevListObjects(t, src, tip, base), mpPackSet(t, pack.Bytes()), "the fallback pack is complete and carries no bytes of the failed attempt")
}

func TestBuildMovePackNegotiated_should_FallBack_When_NegotiationReturnsNoPackfile(t *testing.T) {
	t.Parallel()
	src, _, _, tip := mpHistory(t)
	empty := func(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
		return 0, nil
	}
	var pack bytes.Buffer
	res, err := buildMovePackNegotiated(context.Background(), src, tip, nil, &pack, 1<<30, empty)
	require.NoError(t, err)
	assert.False(t, res.Negotiated)
	assert.Contains(t, res.FallbackReason, "no packfile")
	assert.Equal(t, mpRevListObjects(t, src, tip), mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_NotFallBack_When_PackExceedsTheCap(t *testing.T) {
	t.Parallel()
	_, _, _, tip := mpHistory(t)
	tooLarge := func(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
		return 0, fmt.Errorf("negotiated: %w", ErrPackTooLarge)
	}
	// A nonexistent repoDir makes any fallback fail with a different error, so ErrorIs proves none ran.
	var pack bytes.Buffer
	_, err := buildMovePackNegotiated(context.Background(), filepath.Join(t.TempDir(), "absent"), tip, nil, &pack, 64, tooLarge)
	require.ErrorIs(t, err, ErrPackTooLarge)
	assert.Zero(t, pack.Len(), "nothing reaches the destination when the cap is hit")
}

func TestBuildMovePackNegotiated_should_NotFallBack_When_ContextIsCancelled(t *testing.T) {
	t.Parallel()
	_, _, _, tip := mpHistory(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	failing := func(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
		return 0, errors.New("boom")
	}
	_, err := buildMovePackNegotiated(ctx, filepath.Join(t.TempDir(), "absent"), tip, nil, &bytes.Buffer{}, 1<<30, failing)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "boom", "the negotiation error is returned as is; a fallback would report the open failure instead")
}

func TestBuildMovePackNegotiated_should_BuildDirectly_When_StreamTransportIsUnavailable(t *testing.T) {
	t.Parallel()
	src, base, _, tip := mpHistory(t)
	unavailable := func(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
		return 0, errNegotiationUnavailable
	}
	var pack bytes.Buffer
	res, err := buildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30, unavailable)
	require.NoError(t, err)
	assert.False(t, res.Negotiated)
	assert.Equal(t, mpRevListObjects(t, src, tip, base), mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_NegotiateFromALinkedWorktree_When_SourceDirIsAWorktree(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, base, _, tip := mpHistory(t)
	wt := filepath.Join(t.TempDir(), "wt")
	mpGit(t, src, "worktree", "add", "-q", "-b", "feat", wt, string(tip))
	var pack bytes.Buffer
	res, err := BuildMovePackNegotiated(context.Background(), wt, tip, []backend.CommitSHA{base}, &pack, 1<<30)
	require.NoError(t, err)
	assert.True(t, res.Negotiated, "fallback reason: %q", res.FallbackReason)
	assert.Equal(t, mpRevListObjects(t, src, tip, base), mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_FallBack_When_TheNegotiatedPackIsTruncated(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, base, _, tip := mpHistory(t)
	truncating := func(ctx context.Context, d string, tp backend.CommitSHA, h []backend.CommitSHA, w io.Writer) (int64, error) {
		var full bytes.Buffer
		if _, err := negotiatePack(ctx, d, tp, h, &full); err != nil {
			return 0, err
		}
		n, err := w.Write(full.Bytes()[:full.Len()-5])
		return int64(n), err
	}
	var pack bytes.Buffer
	res, err := buildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30, truncating)
	require.NoError(t, err)
	assert.False(t, res.Negotiated)
	assert.Contains(t, res.FallbackReason, "trailer")
	assert.Equal(t, mpRevListObjects(t, src, tip, base), mpPackSet(t, pack.Bytes()))
}

type failAfterWriter struct {
	left   int
	writes int
}

func (f *failAfterWriter) Write(p []byte) (int, error) {
	f.writes++
	if len(p) > f.left {
		n := f.left
		f.left = 0
		return n, errors.New("disk full")
	}
	f.left -= len(p)
	return len(p), nil
}

func TestBuildMovePackNegotiated_should_NotFallBack_When_TheDestinationWriteFails(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, base, _, tip := mpHistory(t)
	w := &failAfterWriter{left: 20}
	_, err := BuildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, w, 1<<30)
	require.ErrorIs(t, err, errWriteDest)
	assert.Equal(t, 1, w.writes, "no second attempt may append to a partly written destination")
}

func TestBuildMovePackNegotiated_should_SendAnEmptyPack_When_TheTipIsAlreadyCovered(t *testing.T) {
	t.Parallel()
	skipIfStock(t)
	src, _, _, tip := mpHistory(t)
	var pack bytes.Buffer
	res, err := BuildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{tip}, &pack, 1<<30)
	require.NoError(t, err)
	assert.Zero(t, res.Objects, "fallback reason: %q", res.FallbackReason)
	assert.Empty(t, mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_FallBack_When_TheNegotiatedPackHasAnUnsupportedVersion(t *testing.T) {
	t.Parallel()
	src, base, _, tip := mpHistory(t)
	badVersion := func(ctx context.Context, d string, tp backend.CommitSHA, h []backend.CommitSHA, w io.Writer) (int64, error) {
		var full bytes.Buffer
		if _, err := BuildMovePack(ctx, d, tp, h, &full, 1<<30); err != nil {
			return 0, err
		}
		b := full.Bytes()
		b[7] = 9                              // version 9; the trailer below is recomputed so only the version is wrong
		sum := sha1.Sum(b[:len(b)-sha1.Size]) // #nosec G401 -- git's pack checksum
		copy(b[len(b)-sha1.Size:], sum[:])
		n, err := w.Write(b)
		return int64(n), err
	}
	var pack bytes.Buffer
	res, err := buildMovePackNegotiated(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30, badVersion)
	require.NoError(t, err)
	assert.False(t, res.Negotiated)
	assert.Contains(t, res.FallbackReason, "version 9")
	assert.Equal(t, mpRevListObjects(t, src, tip, base), mpPackSet(t, pack.Bytes()))
}

func TestBuildMovePackNegotiated_should_RemoveItsSpoolDirectory_When_ItReturns(t *testing.T) {
	t.Parallel()
	src, base, _, tip := mpHistory(t)
	for name, negotiate := range map[string]negotiator{
		"success": func(ctx context.Context, d string, tp backend.CommitSHA, h []backend.CommitSHA, w io.Writer) (int64, error) {
			res, err := BuildMovePack(ctx, d, tp, h, w, 1<<30)
			return res.Bytes, err
		},
		"failure": func(context.Context, string, backend.CommitSHA, []backend.CommitSHA, io.Writer) (int64, error) {
			return 0, errors.New("boom")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var spool string
			wrapped := func(ctx context.Context, d string, tp backend.CommitSHA, h []backend.CommitSHA, w io.Writer) (int64, error) {
				spool = w.(*cappedWriter).w.(*os.File).Name()
				return negotiate(ctx, d, tp, h, w)
			}
			_, err := negotiateToWriter(context.Background(), src, tip, []backend.CommitSHA{base}, io.Discard, 1<<30, wrapped)
			if name == "failure" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.Contains(t, filepath.Base(filepath.Dir(spool)), "ssq-move-pack-")
			_, statErr := os.Stat(filepath.Dir(spool))
			assert.True(t, os.IsNotExist(statErr), "spool dir %s must be removed", filepath.Dir(spool))
		})
	}
}
