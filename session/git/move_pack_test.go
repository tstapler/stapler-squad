package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/revlist"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

func mpGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := safeexec.CommandContext(context.Background(), "git", args...) // test oracle and fixture builder only
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func mpCommit(t *testing.T, dir, name, body string) backend.CommitSHA {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
	mpGit(t, dir, "add", name)
	mpGit(t, dir, "commit", "-q", "-m", "add "+name)
	return backend.CommitSHA(mpGit(t, dir, "rev-parse", "HEAD"))
}

func mpRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mpGit(t, dir, "init", "-q", "-b", "main")
	return dir
}

func mpApply(dir string, pack []byte, maxBytes int64, tip backend.CommitSHA, haves []backend.CommitSHA) (func(), error) {
	return ApplyMovePack(context.Background(), dir, bytes.NewReader(pack), MovePackLimits{MaxBytes: maxBytes}, tip, haves)
}

func mpPackFiles(t *testing.T, repo string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(repo, ".git", "objects", "pack", "*"))
	require.NoError(t, err)
	return names
}

func TestBuildMovePack_should_CarryOnlyTheDelta_When_TargetAdvertisesAnAncestor(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	base := mpCommit(t, src, "a.txt", strings.Repeat("base\n", 200))
	tip := mpCommit(t, src, "b.txt", "new work\n")

	var full, delta bytes.Buffer
	fres, err := BuildMovePack(context.Background(), src, tip, nil, &full, 1<<30)
	require.NoError(t, err)
	dres, err := BuildMovePack(context.Background(), src, tip, []backend.CommitSHA{base}, &delta, 1<<30)
	require.NoError(t, err)

	assert.Equal(t, 0, fres.Haves)
	assert.Equal(t, 1, dres.Haves)
	assert.Less(t, dres.Objects, fres.Objects, "advertised ancestor must shrink the pack")
	assert.Equal(t, 3, dres.Objects, "one commit, its tree, the new blob")
	assert.Less(t, delta.Len(), full.Len())
}

func TestBuildMovePack_should_FallBackToFullHistory_When_AdvertisedTipsAreUnknownHere(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	mpCommit(t, src, "a.txt", "a\n")
	tip := mpCommit(t, src, "b.txt", "b\n")
	var full, unknown bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &full, 1<<30)
	require.NoError(t, err)
	res, err := BuildMovePack(context.Background(), src, tip, []backend.CommitSHA{backend.CommitSHA(strings.Repeat("1", 40))}, &unknown, 1<<30)
	require.NoError(t, err)
	assert.Equal(t, 0, res.Haves, "a tip the source lacks is not a delta base")
	assert.Equal(t, full.Len(), unknown.Len())
}

func TestBuildMovePack_should_ReturnTooLarge_When_PackExceedsCap(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "a.txt", strings.Repeat("x", 4096))
	var buf bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &buf, 64)
	require.ErrorIs(t, err, ErrPackTooLarge)
}

func TestBuildMovePack_should_Fail_When_TipIsNotACommitHere(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	mpCommit(t, src, "a.txt", "a\n")
	_, err := BuildMovePack(context.Background(), src, backend.CommitSHA(strings.Repeat("2", 40)), nil, &bytes.Buffer{}, 1<<20)
	require.Error(t, err)
}

func TestApplyMovePack_should_LandTipAndVerifyWithGitFsck_When_DeltaIsAppliedOverSharedBase(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	base := mpCommit(t, src, "a.txt", strings.Repeat("base\n", 50))
	dst := t.TempDir()
	mpGit(t, dst, "clone", "-q", src, "clone")
	dstRepo := filepath.Join(dst, "clone")
	tip := mpCommit(t, src, "b.txt", "new work\n")

	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30)
	require.NoError(t, err)
	_, err = mpApply(dstRepo, pack.Bytes(), 1<<30, tip, []backend.CommitSHA{base})
	require.NoError(t, err)
	require.NoError(t, SetMoveBranch(dstRepo, "feat/x", tip))

	assert.Equal(t, string(tip), mpGit(t, dstRepo, "rev-parse", "refs/heads/feat/x"))
	mpGit(t, dstRepo, "fsck", "--strict") // the oracle: the object store is consistent
}

func TestApplyMovePack_should_RejectPack_When_TipMissing(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	have := mpCommit(t, src, "a.txt", "a\n")
	tip := mpCommit(t, src, "b.txt", "b\n")
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, have, nil, &pack, 1<<30)
	require.NoError(t, err)
	dst := mpRepo(t)
	_, err = mpApply(dst, pack.Bytes(), 1<<30, tip, nil)
	require.ErrorIs(t, err, ErrPackTipMissing)
}

func TestApplyMovePack_should_RejectPack_When_HistoryIsIncomplete(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	base := mpCommit(t, src, "a.txt", "a\n")
	tip := mpCommit(t, src, "b.txt", "b\n")
	var pack bytes.Buffer
	// Built as a delta over base, applied to a repository that does not have base.
	_, err := BuildMovePack(context.Background(), src, tip, []backend.CommitSHA{base}, &pack, 1<<30)
	require.NoError(t, err)
	dst := mpRepo(t)
	_, err = mpApply(dst, pack.Bytes(), 1<<30, tip, nil)
	require.ErrorIs(t, err, ErrPackNotConnected)
}

func TestApplyMovePack_should_RejectGarbageAndOversize(t *testing.T) {
	t.Parallel()
	dst := mpRepo(t)
	tip := backend.CommitSHA(strings.Repeat("3", 40))
	_, gerr := mpApply(dst, []byte("not a pack"), 1<<20, tip, nil)
	require.Error(t, gerr)

	src := mpRepo(t)
	real := mpCommit(t, src, "a.txt", strings.Repeat("y", 4096))
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, real, nil, &pack, 1<<30)
	require.NoError(t, err)
	_, err = mpApply(mpRepo(t), pack.Bytes(), 32, real, nil)
	require.ErrorIs(t, err, ErrPackTooLarge)
}

func TestApplyMovePack_should_StopOnCancelledContext(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "a.txt", "a\n")
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &pack, 1<<30)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = ApplyMovePack(ctx, mpRepo(t), bytes.NewReader(pack.Bytes()), MovePackLimits{MaxBytes: 1 << 30}, tip, nil)
	require.Error(t, err)
}

func TestSetMoveBranch_should_CreateReuseFastForwardAndRefuseDiverged(t *testing.T) {
	t.Parallel()
	repo := mpRepo(t)
	c1 := mpCommit(t, repo, "a.txt", "1\n")
	c2 := mpCommit(t, repo, "a.txt", "2\n")
	mpGit(t, repo, "branch", "side", string(c1))
	mpGit(t, repo, "checkout", "-q", "side")
	c3 := mpCommit(t, repo, "c.txt", "3\n")
	mpGit(t, repo, "checkout", "-q", "main")

	require.NoError(t, SetMoveBranch(repo, "feat/new", c1), "absent branch is created")
	require.NoError(t, SetMoveBranch(repo, "feat/new", c1), "equal tip is reused")
	require.NoError(t, SetMoveBranch(repo, "feat/new", c2), "strict ancestor is fast-forwarded")
	assert.Equal(t, string(c2), mpGit(t, repo, "rev-parse", "refs/heads/feat/new"))
	err := SetMoveBranch(repo, "feat/new", c3)
	require.ErrorIs(t, err, ErrMoveBranchDiverged)
	assert.Equal(t, string(c2), mpGit(t, repo, "rev-parse", "refs/heads/feat/new"), "a diverged branch is never moved")
	err = SetMoveBranch(repo, "feat/new", c1)
	require.ErrorIs(t, err, ErrMoveBranchDiverged, "a rewind is not a fast-forward")
}

func TestListMoveHaves_should_ListBranchAndRemoteTipsNewestFirstAndCap(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	c1 := mpCommit(t, src, "a.txt", "1\n")
	mpGit(t, src, "branch", "old", string(c1))
	c2 := mpCommit(t, src, "a.txt", "2\n")
	got, err := ListMoveHaves(context.Background(), src, 10)
	require.NoError(t, err)
	assert.ElementsMatch(t, []backend.CommitSHA{c1, c2}, got)
	capped, err := ListMoveHaves(context.Background(), src, 1)
	require.NoError(t, err)
	assert.Len(t, capped, 1)
}

func TestApplyMovePack_should_AcceptPack_When_SizeIsExactlyTheCap(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "a.txt", "a\n")
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &pack, 1<<30)
	require.NoError(t, err)
	_, err = mpApply(mpRepo(t), pack.Bytes(), int64(pack.Len()), tip, nil)
	require.NoError(t, err, "a pack of exactly the cap is within it")
	_, err = mpApply(mpRepo(t), pack.Bytes(), int64(pack.Len())-1, tip, nil)
	require.ErrorIs(t, err, ErrPackTooLarge, "one byte over the cap is refused")
}

func TestApplyMovePack_should_RefuseBeforeStoring_When_DeclaredSizeExceedsLimits(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "zeros.bin", string(make([]byte, 8<<20)))
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &pack, 1<<30)
	require.NoError(t, err)
	require.Less(t, pack.Len(), 1<<20, "zeros compress to almost nothing")

	dst := mpRepo(t)
	before := mpPackFiles(t, dst)
	lim := func(l MovePackLimits) error {
		l.MaxBytes = 1 << 30
		_, err := ApplyMovePack(context.Background(), dst, bytes.NewReader(pack.Bytes()), l, tip, nil)
		return err
	}
	require.ErrorIs(t, lim(MovePackLimits{MaxObjectBytes: 1 << 20}), ErrPackTooLarge, "per-object declared size")
	require.ErrorIs(t, lim(MovePackLimits{MaxInflatedBytes: 1 << 20}), ErrPackTooLarge, "summed declared size")
	require.ErrorIs(t, lim(MovePackLimits{MaxObjects: 2}), ErrPackTooLarge, "object count")
	assert.Equal(t, before, mpPackFiles(t, dst), "a refused pack is never stored")
	require.NoError(t, lim(MovePackLimits{}), "defaults admit a normal pack")
}

func TestApplyMovePack_should_RejectPack_When_ABlobIsMissing(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "a.txt", "payload\n")
	repo, err := OpenRepo(src)
	require.NoError(t, err)
	all, err := revlist.Objects(repo.Storer, []plumbing.Hash{plumbing.NewHash(string(tip))}, nil)
	require.NoError(t, err)
	var kept []plumbing.Hash
	for _, h := range all {
		if o, oerr := repo.Storer.EncodedObject(plumbing.AnyObject, h); oerr == nil && o.Type() == plumbing.BlobObject {
			continue
		}
		kept = append(kept, h)
	}
	require.Len(t, kept, len(all)-1)
	var pack bytes.Buffer
	_, err = packfile.NewEncoder(&pack, repo.Storer, false).Encode(kept, 0)
	require.NoError(t, err)

	dst := mpRepo(t)
	before := mpPackFiles(t, dst)
	_, err = mpApply(dst, pack.Bytes(), 1<<30, tip, nil)
	require.ErrorIs(t, err, ErrPackNotConnected)
	assert.Equal(t, before, mpPackFiles(t, dst), "a failed apply removes the pack it stored")
}

func TestApplyMovePack_should_RemoveStoredPack_When_DiscardIsCalled(t *testing.T) {
	t.Parallel()
	src := mpRepo(t)
	tip := mpCommit(t, src, "a.txt", "a\n")
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, nil, &pack, 1<<30)
	require.NoError(t, err)
	dst := mpRepo(t)
	before := mpPackFiles(t, dst)
	discard, err := mpApply(dst, pack.Bytes(), 1<<30, tip, nil)
	require.NoError(t, err)
	require.NotEqual(t, before, mpPackFiles(t, dst), "the pack is stored")
	discard()
	assert.Equal(t, before, mpPackFiles(t, dst), "discard removes only what this apply added")
}

// shallowMergeFixture builds the shape of a live return move that failed with "object not found":
// the target is a depth-1 clone at c2, and the incoming tip is a merge whose second parent forks
// from c1, an ancestor of c2 the shallow target does not hold.
func shallowMergeFixture(t *testing.T) (src, target string, tip backend.CommitSHA) {
	t.Helper()
	src = mpRepo(t)
	c1 := mpCommit(t, src, "a.txt", "1\n")
	mpCommit(t, src, "b.txt", "2\n")
	dst := t.TempDir()
	mpGit(t, dst, "clone", "-q", "--depth", "1", "file://"+src, "clone")
	target = filepath.Join(dst, "clone")
	mpGit(t, src, "checkout", "-q", "-b", "side", string(c1))
	mpCommit(t, src, "side.txt", "s\n")
	mpGit(t, src, "checkout", "-q", "main")
	mpCommit(t, src, "c.txt", "3\n")
	mpGit(t, src, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	return src, target, backend.CommitSHA(mpGit(t, src, "rev-parse", "HEAD"))
}

func TestListMoveHaves_should_AdvertiseNothing_When_TheRepositoryIsShallow(t *testing.T) {
	t.Parallel()
	_, target, _ := shallowMergeFixture(t)
	require.Equal(t, "true", mpGit(t, target, "rev-parse", "--is-shallow-repository"))
	got, err := ListMoveHaves(context.Background(), target, 10)
	require.NoError(t, err)
	assert.Empty(t, got, "a shallow clone's tips have no ancestry, so a pack must not be thinned against them")
}

func TestApplyMovePack_should_LandACompleteHistory_When_TheTargetIsAShallowClone(t *testing.T) {
	t.Parallel()
	src, target, tip := shallowMergeFixture(t)
	haves, err := ListMoveHaves(context.Background(), target, MaxHavesForTest)
	require.NoError(t, err)

	var pack bytes.Buffer
	_, err = BuildMovePack(context.Background(), src, tip, haves, &pack, 1<<30)
	require.NoError(t, err)
	landing, err := ListMoveHaves(context.Background(), target, MaxHavesForTest)
	require.NoError(t, err)
	_, err = mpApply(target, pack.Bytes(), 1<<30, tip, landing)
	require.NoError(t, err)
	require.NoError(t, SetMoveBranch(target, "feat/x", tip))
	mpGit(t, target, "fsck", "--strict")
	assert.Equal(t, string(tip), mpGit(t, target, "rev-parse", "refs/heads/feat/x"))
}

func TestApplyMovePack_should_NameTheShallowClone_When_APackThinnedAgainstItsTipsArrives(t *testing.T) {
	t.Parallel()
	src, target, tip := shallowMergeFixture(t)
	head := backend.CommitSHA(mpGit(t, target, "rev-parse", "HEAD"))

	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, tip, []backend.CommitSHA{head}, &pack, 1<<30)
	require.NoError(t, err)
	_, err = mpApply(target, pack.Bytes(), 1<<30, tip, []backend.CommitSHA{head})
	require.ErrorIs(t, err, ErrPackNotConnected)
	assert.Contains(t, err.Error(), "shallow")
}

const MaxHavesForTest = 256
