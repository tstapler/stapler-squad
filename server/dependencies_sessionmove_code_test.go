package server

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeCodeOps struct {
	published []string
	cleaned   []string
	fetched   []movegit.FetchInput
	fetchErr  error
	discarded []string
}

func (f *fakeCodeOps) PublishRef(_ context.Context, dir string, id movespec.MoveID, tip backend.CommitSHA) (backend.RefName, error) {
	f.published = append(f.published, dir+"|"+string(tip))
	return movegit.MoveRef(id), nil
}
func (f *fakeCodeOps) CleanupRef(_ context.Context, dir string, _ movespec.MoveID) error {
	f.cleaned = append(f.cleaned, dir)
	return nil
}
func (f *fakeCodeOps) FetchIntoWorktree(_ context.Context, in movegit.FetchInput) error {
	f.fetched = append(f.fetched, in)
	return f.fetchErr
}

func (f *fakeCodeOps) DiscardFetched(_ context.Context, worktree string, _ movespec.MoveID) error {
	f.discarded = append(f.discarded, worktree)
	return nil
}

func newCodeFixture() (liveMoveCode, *fakeCodeOps) {
	ops := &fakeCodeOps{}
	return liveMoveCode{
		Ops: ops,
		SourceDir: func(u movespec.SessionUUID) (string, bool) {
			if u == "u1" {
				return "/src/wt", true
			}
			return "", false
		},
		MoveDir: func(_ context.Context, id movespec.MoveID) (string, bool) {
			if id == "known" {
				return "/src/wt", true
			}
			return "", false
		},
		TargetPaths:     func(sessionmove.FetchRequest) (string, string, error) { return "/tgt/repo", "/tgt/wt", nil },
		FetchedWorktree: func(u movespec.SessionUUID) string { return "/tgt/move-" + string(u) },
	}, ops
}

func TestLiveMoveCode_should_PublishFromSessionDir_When_Known(t *testing.T) {
	t.Parallel()
	c, ops := newCodeFixture()
	require.NoError(t, c.PublishRef(context.Background(), "m1", "u1", "abc"))
	assert.Equal(t, []string{"/src/wt|abc"}, ops.published)
	assert.ErrorIs(t, c.PublishRef(context.Background(), "m1", "zz", "abc"), errMoveDirUnknown)
}

func TestLiveMoveCode_should_FetchIntoComputedWorktree_And_ReturnIt(t *testing.T) {
	t.Parallel()
	c, ops := newCodeFixture()
	wt, err := c.FetchIntoWorktree(context.Background(), sessionmove.FetchRequest{MoveID: "m1", Branch: "b", Tip: "t"})
	require.NoError(t, err)
	assert.Equal(t, "/tgt/wt", wt)
	require.Len(t, ops.fetched, 1)
	assert.Equal(t, "/tgt/repo", ops.fetched[0].RepoDir)
	assert.Equal(t, backend.CommitSHA("t"), ops.fetched[0].Tip)
}

func TestLiveMoveCode_should_ReturnNoPath_When_FetchFails(t *testing.T) {
	t.Parallel()
	c, ops := newCodeFixture()
	ops.fetchErr = errors.New("diverged")
	wt, err := c.FetchIntoWorktree(context.Background(), sessionmove.FetchRequest{MoveID: "m1", Branch: "b", Tip: "t"})
	assert.Error(t, err)
	assert.Empty(t, wt)
}

func TestLiveMoveCode_should_FailCleanup_When_MoveDirUnknown_So_NoLeakIsRecordedAsCleaned(t *testing.T) {
	t.Parallel()
	c, ops := newCodeFixture()
	require.ErrorIs(t, c.CleanupRef(context.Background(), "other"), errMoveDirUnknown)
	assert.Empty(t, ops.cleaned)
	require.NoError(t, c.CleanupRef(context.Background(), "known"))
	assert.Equal(t, []string{"/src/wt"}, ops.cleaned)
}

func TestLiveMoveCode_should_DiscardTheWorktreeDerivedFromTheSession(t *testing.T) {
	t.Parallel()
	c, ops := newCodeFixture()
	require.NoError(t, c.DiscardFetched(context.Background(), "u1", "m1"))
	assert.Equal(t, []string{"/tgt/move-u1"}, ops.discarded)
	c.FetchedWorktree = nil
	require.NoError(t, c.DiscardFetched(context.Background(), "u1", "m1"), "no resolver, nothing to discard")
}
