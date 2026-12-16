package movegit

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

// offlineTarget is a repository holding only the history up to base and no remote: the
// credential-less workspace the peer transport exists for. It lacks every later object.
func offlineTarget(t *testing.T, r *rig, base backend.CommitSHA) string {
	t.Helper()
	tmpBranch := "ssqbase" + string(base)[:8]
	rawGit(t, r.work, "branch", "-f", tmpBranch, string(base))
	target := filepath.Join(t.TempDir(), "clone")
	require.NoError(t, os.MkdirAll(target, 0o700))
	rawGit(t, target, "init", "-q", "-b", "scratch")
	rawGit(t, target, "config", "user.email", "t@example.com")
	rawGit(t, target, "config", "user.name", "t")
	rawGit(t, target, "fetch", "-q", r.work, "refs/heads/"+tmpBranch+":refs/heads/base")
	rawGit(t, target, "checkout", "-q", "--detach", string(base))
	return target
}

func stagePack(t *testing.T, r *rig, target string, tip backend.CommitSHA) (string, git.MovePackResult) {
	t.Helper()
	haves, err := r.g.Haves(context.Background(), target)
	require.NoError(t, err)
	var buf bytes.Buffer
	res, err := r.g.BuildPack(context.Background(), r.work, tip, haves, &buf)
	require.NoError(t, err)
	p := filepath.Join(t.TempDir(), "git.pack")
	require.NoError(t, os.WriteFile(p, buf.Bytes(), 0o600))
	return p, res
}

func TestFetchIntoWorktree_should_LandTipFromPeerPack_When_TargetHasNoRemote(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipA)
	pack, res := stagePack(t, r, target, r.tipB)
	require.Equal(t, 1, res.Haves, "the target's advertised tip is the delta base")

	wt := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, r.g.FetchIntoWorktree(context.Background(), FetchInput{
		RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack,
	}))
	require.Equal(t, string(r.tipB), strings.TrimSpace(rawGit(t, wt, "rev-parse", "HEAD")))
	require.Empty(t, strings.TrimSpace(rawGit(t, wt, "status", "--porcelain")))
	rawGit(t, target, "fsck", "--strict")
}

func TestFetchIntoWorktree_should_FastForwardStaleBranchFromPeerPack_And_RefuseDiverged(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	ctx := context.Background()

	stale := offlineTarget(t, r, r.tipA)
	rawGit(t, stale, "branch", "claudesquad/fix", string(r.tipA))
	pack, _ := stagePack(t, r, stale, r.tipB)
	wt := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: stale, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack}))
	require.Equal(t, string(r.tipB), strings.TrimSpace(rawGit(t, wt, "rev-parse", "HEAD")))

	div := offlineTarget(t, r, r.tipA)
	rawGit(t, div, "checkout", "-q", "-b", "claudesquad/fix", string(r.tipA))
	require.NoError(t, os.WriteFile(filepath.Join(div, "z"), []byte("z"), 0o600))
	rawGit(t, div, "add", "z")
	rawGit(t, div, "commit", "-q", "-m", "diverge")
	divTip := strings.TrimSpace(rawGit(t, div, "rev-parse", "HEAD"))
	rawGit(t, div, "checkout", "-q", "--detach", string(r.tipA))
	pack2, _ := stagePack(t, r, div, r.tipB)
	packsBefore := packFiles(t, div)
	wt2 := filepath.Join(t.TempDir(), "wt")
	err := r.g.FetchIntoWorktree(ctx, FetchInput{RepoDir: div, WorktreePath: wt2, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack2})
	require.ErrorIs(t, err, ErrStaleTipDiverged)
	require.NoDirExists(t, wt2)
	require.Equal(t, divTip, strings.TrimSpace(rawGit(t, div, "rev-parse", "refs/heads/claudesquad/fix")), "a diverged branch never moves")
	require.Equal(t, packsBefore, packFiles(t, div), "a refused landing removes the pack it stored")
}

func packFiles(t *testing.T, repo string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(repo, ".git", "objects", "pack", "*"))
	require.NoError(t, err)
	return names
}

func TestFetchIntoWorktree_should_RefusePack_When_BranchIsCheckedOutInAWorktree(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipA)
	rawGit(t, target, "checkout", "-q", "-b", "claudesquad/fix", string(r.tipA)) // stays checked out
	pack, _ := stagePack(t, r, target, r.tipB)
	packsBefore := packFiles(t, target)
	wt := filepath.Join(t.TempDir(), "wt")
	err := r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack})
	require.ErrorIs(t, err, ErrBranchCheckedOut)
	require.NoDirExists(t, wt)
	require.Equal(t, string(r.tipA), strings.TrimSpace(rawGit(t, target, "rev-parse", "refs/heads/claudesquad/fix")), "the checked-out branch must not move")
	require.Equal(t, packsBefore, packFiles(t, target), "nothing is stored before the refusal")
}

func TestFetchIntoWorktree_should_NotCreateBranch_When_PackDoesNotContainManifestTip(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipA)
	pack, _ := stagePack(t, r, target, r.tipA) // carries nothing the target lacks, not tipB
	wt := filepath.Join(t.TempDir(), "wt")
	err := r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack})
	require.ErrorIs(t, err, git.ErrPackTipMissing)
	require.NoDirExists(t, wt)
	exists, err := r.g.Backend.RefExists(context.Background(), localLoc(target), "refs/heads/claudesquad/fix")
	require.NoError(t, err)
	require.False(t, exists, "no ref may move for a pack that misses the signed tip")
}

func TestFetchIntoWorktree_should_RefuseStagedPack_When_NotARegularFile(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipA)
	pack, _ := stagePack(t, r, target, r.tipB)
	link := filepath.Join(filepath.Dir(pack), "link.pack")
	require.NoError(t, os.Symlink(pack, link))
	err := r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: filepath.Join(t.TempDir(), "wt"), Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: link})
	require.ErrorIs(t, err, ErrPackNotRegular)
}

func TestFetchIntoWorktree_should_RefusePack_When_OverCap(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipA)
	pack, _ := stagePack(t, r, target, r.tipB)
	g := *r.g
	g.MaxPackBytes = 16
	err := g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: filepath.Join(t.TempDir(), "wt"), Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: pack})
	require.ErrorIs(t, err, git.ErrPackTooLarge)
}

func TestFetchIntoWorktree_should_NeedNoPack_When_LocalBranchAlreadyAtTip(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	target := offlineTarget(t, r, r.tipB)
	rawGit(t, target, "branch", "claudesquad/fix", string(r.tipB))
	wt := filepath.Join(t.TempDir(), "wt")
	require.NoError(t, r.g.FetchIntoWorktree(context.Background(), FetchInput{RepoDir: target, WorktreePath: wt, Branch: "claudesquad/fix", MoveID: testMoveID, Tip: r.tipB, PackPath: filepath.Join(t.TempDir(), "missing.pack")}))
}

func TestBuildPack_should_ShrinkWithAdvertisedHaves(t *testing.T) {
	t.Parallel()
	r := newRig(t, "claudesquad/fix")
	var full bytes.Buffer
	fres, err := r.g.BuildPack(context.Background(), r.work, r.tipB, nil, &full)
	require.NoError(t, err)
	_, dres := stagePack(t, r, offlineTarget(t, r, r.tipA), r.tipB)
	require.Less(t, dres.Objects, fres.Objects)
}
