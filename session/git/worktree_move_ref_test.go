package git

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/executor/safeexec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/git/backend/cli"
	"github.com/tstapler/stapler-squad/session/git/internal/gittest"
	"github.com/tstapler/stapler-squad/session/tmux"
)

const moveRef = backend.RefName(MoveRefPrefix + "01J5ZZZZZZZZZZZZZZZZZZZZZZ")

// moveRig is a working repo with two commits and a bare origin.
type moveRig struct {
	work, origin string
	tipA, tipB   backend.CommitSHA
	be           backend.Backend
	loc          backend.RepoLocation
}

func newMoveRig(t *testing.T) moveRig {
	t.Helper()
	base := t.TempDir()
	origin := filepath.Join(base, "origin.git")
	work := filepath.Join(base, "work")
	require.NoError(t, os.MkdirAll(work, 0o700))
	gittest.RunGit(t, base, "init", "--bare", "-q", origin)
	gittest.RunGit(t, work, "init", "-q", "-b", "main")
	gittest.RunGit(t, work, "config", "user.email", "t@example.com")
	gittest.RunGit(t, work, "config", "user.name", "t")
	gittest.RunGit(t, work, "remote", "add", "origin", origin)
	commit := func(name string) backend.CommitSHA {
		require.NoError(t, os.WriteFile(filepath.Join(work, name), []byte(name), 0o600))
		gittest.RunGit(t, work, "add", name)
		gittest.RunGit(t, work, "commit", "-q", "-m", name)
		return backend.CommitSHA(strings.TrimSpace(gittest.RunGit(t, work, "rev-parse", "HEAD")))
	}
	a := commit("a")
	b := commit("b")
	return moveRig{work: work, origin: origin, tipA: a, tipB: b, be: cli.New(tmux.LocalRunner{}), loc: backend.Local{Root: backend.RepoRoot(work)}}
}

func (r moveRig) remoteRef(t *testing.T, ref string) string {
	t.Helper()
	out, err := safeexec.CommandContext(context.Background(), "git", "-C", r.origin, "rev-parse", "--verify", "-q", ref).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func TestPushRef_should_CreateRef_When_AbsentAndReturnExists_When_DifferentTipPushed(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	require.NoError(t, PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipA))
	require.Equal(t, string(r.tipA), r.remoteRef(t, string(moveRef)))

	err := PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipB)
	require.ErrorIs(t, err, ErrRefExists)
	require.Equal(t, string(r.tipA), r.remoteRef(t, string(moveRef)), "remote ref must be unchanged")

	require.NoError(t, PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipA), "same tip is an idempotent success")
}

func TestPushRef_should_RefuseFastForward_When_NewTipDescendsFromExisting(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	require.NoError(t, PushRef(context.Background(), r.be, r.loc, "origin", moveRef, r.tipA))
	// tipB descends from tipA: a plain push would fast-forward; create-only must not.
	require.ErrorIs(t, PushRef(context.Background(), r.be, r.loc, "origin", moveRef, r.tipB), ErrRefExists)
	require.Equal(t, string(r.tipA), r.remoteRef(t, string(moveRef)))
}

func TestBackendPush_should_RejectCreateOnly_When_RefAlreadyExistsOnRemote(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	req := backend.PushRequest{Remote: "origin", Source: r.tipA, Dest: moveRef, CreateOnly: true}
	require.NoError(t, r.be.Push(ctx, r.loc, req))
	req.Source = r.tipB
	require.Error(t, r.be.Push(ctx, r.loc, req), "the atomic lease must reject, independent of the pre-check")
	require.Equal(t, string(r.tipA), r.remoteRef(t, string(moveRef)))
}

func TestBackendPush_should_RejectUnsafeArguments(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	for name, req := range map[string]backend.PushRequest{
		"source_not_sha":    {Remote: "origin", Source: "--upload-pack=x", Dest: moveRef},
		"dest_with_colon":   {Remote: "origin", Source: r.tipA, Dest: "refs/a:refs/b"},
		"dest_leading_dash": {Remote: "origin", Source: r.tipA, Dest: "-f"},
		"no_remote":         {Source: r.tipA, Dest: moveRef},
		"branch_and_dest":   {Remote: "origin", Branch: "x", Source: r.tipA, Dest: moveRef},
		"force_and_create":  {Remote: "origin", Source: r.tipA, Dest: moveRef, Force: true, CreateOnly: true},
	} {
		require.ErrorIs(t, r.be.Push(ctx, r.loc, req), backend.ErrInvalidArgument, name)
	}
}

func TestDeleteRemoteRef_should_RemoveRefAndBeIdempotent(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	require.NoError(t, PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipA))
	require.NoError(t, DeleteRemoteRef(ctx, r.be, r.loc, "origin", moveRef))
	require.Empty(t, r.remoteRef(t, string(moveRef)))
	require.NoError(t, DeleteRemoteRef(ctx, r.be, r.loc, "origin", moveRef))
	require.ErrorIs(t, r.be.Push(ctx, r.loc, backend.PushRequest{Remote: "origin", Dest: moveRef, Delete: true, Source: r.tipA}), backend.ErrInvalidArgument)
}

func TestListRemoteRef_should_MatchGitLsRemote_When_ThreeRefsExist(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	for i, id := range []string{"01J5ZZZZZZZZZZZZZZZZZZZZZA", "01J5ZZZZZZZZZZZZZZZZZZZZZB", "01J5ZZZZZZZZZZZZZZZZZZZZZC"} {
		tip := r.tipA
		if i == 1 {
			tip = r.tipB
		}
		require.NoError(t, PushRef(ctx, r.be, r.loc, "origin", backend.RefName(MoveRefPrefix+id), tip))
	}
	got, err := ListRemoteRef(ctx, r.be, r.loc, "origin", MoveRefPrefix+"*")
	require.NoError(t, err)
	oracle := strings.Fields(gittest.RunGit(t, r.work, "ls-remote", "origin", MoveRefPrefix+"*"))
	want := make([]string, 0, 2*len(got))
	for _, ref := range got {
		want = append(want, string(ref.SHA), string(ref.Name))
	}
	require.Len(t, got, 3)
	require.ElementsMatch(t, oracle, want)
}

func TestFetchRef_should_PlaceRemoteRefInLocalRef(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx := context.Background()
	require.NoError(t, PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipB))

	target := filepath.Join(t.TempDir(), "target")
	gittest.RunGit(t, filepath.Dir(target), "clone", "-q", "--no-checkout", r.origin, target)
	loc := backend.Local{Root: backend.RepoRoot(target)}
	local := backend.RefName("refs/heads/claudesquad/spike-a")
	require.NoError(t, FetchRef(ctx, r.be, loc, "origin", moveRef, local))
	got := strings.TrimSpace(gittest.RunGit(t, target, "rev-parse", string(local)))
	require.Equal(t, string(r.tipB), got)
}

func TestPushRef_should_ReturnPromptlyWithError_When_ContextAlreadyExpired(t *testing.T) {
	t.Parallel()
	r := newMoveRig(t)
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancel()
	start := time.Now()
	err := PushRef(ctx, r.be, r.loc, "origin", moveRef, r.tipA)
	require.Error(t, err)
	require.False(t, errors.Is(err, ErrRefExists))
	require.Less(t, time.Since(start), 5*time.Second)
}
