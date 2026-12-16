package git

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	require.NoError(t, ApplyMovePack(context.Background(), dstRepo, &pack, 1<<30, tip, []backend.CommitSHA{base}))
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
	err = ApplyMovePack(context.Background(), dst, &pack, 1<<30, tip, nil)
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
	err = ApplyMovePack(context.Background(), dst, &pack, 1<<30, tip, nil)
	require.ErrorIs(t, err, ErrPackNotConnected)
}

func TestApplyMovePack_should_RejectGarbageAndOversize(t *testing.T) {
	t.Parallel()
	dst := mpRepo(t)
	tip := backend.CommitSHA(strings.Repeat("3", 40))
	require.Error(t, ApplyMovePack(context.Background(), dst, strings.NewReader("not a pack"), 1<<20, tip, nil))

	src := mpRepo(t)
	real := mpCommit(t, src, "a.txt", strings.Repeat("y", 4096))
	var pack bytes.Buffer
	_, err := BuildMovePack(context.Background(), src, real, nil, &pack, 1<<30)
	require.NoError(t, err)
	err = ApplyMovePack(context.Background(), mpRepo(t), &pack, 32, real, nil)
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
	require.Error(t, ApplyMovePack(ctx, mpRepo(t), &pack, 1<<30, tip, nil))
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
