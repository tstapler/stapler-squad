package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeMoveInstance struct {
	snap      domain.InstanceSnapshot
	archived  []time.Time
	cleared   int
	archiveEr error
	conv      *domain.ClaudeSessionData
}

func (f *fakeMoveInstance) Snapshot() *domain.InstanceSnapshot { s := f.snap; return &s }
func (f *fakeMoveInstance) ArchiveWithStop(t time.Time) error {
	if f.archiveEr != nil {
		return f.archiveEr
	}
	f.archived = append(f.archived, t)
	f.snap.ArchivedAt = &t
	return nil
}
func (f *fakeMoveInstance) GetClaudeSession() *domain.ClaudeSessionData { return f.conv }
func (f *fakeMoveInstance) SetArchivedAt(t *time.Time) {
	if t == nil {
		f.cleared++
	}
	f.snap.ArchivedAt = t
}

type fakeQuiescer struct {
	busy      bool
	approvals []string
	alive     bool
	resumed   int
	interrupt []bool
}

func (q *fakeQuiescer) Quiesce(_ context.Context, _ movespec.SessionUUID, interrupt bool) (sessionmove.QuiesceResult, error) {
	q.interrupt = append(q.interrupt, interrupt)
	return sessionmove.QuiesceResult{TipSHA: "abc", PaneDeadVerified: true}, nil
}
func (q *fakeQuiescer) Resume(context.Context, movespec.SessionUUID) error { q.resumed++; return nil }
func (q *fakeQuiescer) PaneAlive(context.Context, movespec.SessionUUID) (bool, error) {
	return q.alive, nil
}
func (q *fakeQuiescer) Busy(movespec.SessionUUID) (bool, []string) { return q.busy, q.approvals }

func newMoveSourceFixture(t *testing.T) (liveMoveSource, *fakeMoveInstance, *fakeQuiescer, *[]movespec.SessionUUID) {
	t.Helper()
	inst := &fakeMoveInstance{snap: domain.InstanceSnapshot{
		UUID: "u1", Title: "t", Branch: "b", Program: "/usr/bin/claude --x", SessionType: domain.SessionTypeNewWorktree,
		Tags: []string{"a"}, CreatedAt: time.Unix(1, 0).UTC(),
	}}
	q := &fakeQuiescer{}
	var revived []movespec.SessionUUID
	src := liveMoveSource{
		Lookup: func(u string) (moveLiveInstance, bool) {
			if u == "u1" {
				return inst, true
			}
			return nil, false
		},
		Q: q,
		Revive: func(_ context.Context, u movespec.SessionUUID) error {
			revived = append(revived, u)
			return nil
		},
	}
	return src, inst, q, &revived
}

func TestLiveMoveSource_should_ProjectSnapshot_When_SessionLive(t *testing.T) {
	t.Parallel()
	src, inst, q, _ := newMoveSourceFixture(t)
	q.busy, q.approvals = true, []string{"ap1"}
	inst.snap.GitHub.GitHubOwner = "o"
	inst.snap.GitHub.GitHubPRURL = "https://x/pr/1"
	inst.conv = &domain.ClaudeSessionData{ConversationUUID: "conv-1"}

	info, err := src.Snapshot(context.Background(), "u1")
	require.NoError(t, err)
	assert.Equal(t, movespec.ProgramClaude, info.Projection.ProgramKind)
	assert.Equal(t, "new_worktree", info.Projection.SessionType)
	assert.Equal(t, []string{"https://x/pr/1"}, info.Projection.PullRequestURLs)
	assert.Equal(t, "conv-1", info.Projection.ClaudeConversationID)
	assert.True(t, info.Busy)
	assert.Equal(t, []string{"ap1"}, info.PendingApprovals)
	assert.Equal(t, "o", info.RepoOwner)
	assert.False(t, info.Archived)
}

func TestLiveMoveSource_should_ErrNotLive_When_UnknownSession(t *testing.T) {
	t.Parallel()
	src, _, _, _ := newMoveSourceFixture(t)
	_, err := src.Snapshot(context.Background(), "nope")
	assert.True(t, errors.Is(err, errMoveSessionNotLive))
	assert.True(t, errors.Is(src.FenceLocal(context.Background(), "nope", time.Now()), errMoveSessionNotLive))
}

func TestLiveMoveSource_should_RefuseUnknownProgram_When_Projecting(t *testing.T) {
	t.Parallel()
	for prog, want := range map[string]movespec.ProgramKind{
		"claude": movespec.ProgramClaude, "/opt/bin/pi -x": movespec.ProgramPi, "aider": movespec.ProgramUnsupported, "": movespec.ProgramUnsupported,
	} {
		assert.Equal(t, want, programKindOf(prog), prog)
	}
}

func TestLiveMoveSource_should_ArchiveThenClear_When_FencedAndUnfenced(t *testing.T) {
	t.Parallel()
	src, inst, _, revived := newMoveSourceFixture(t)
	at := time.Unix(50, 0).UTC()
	require.NoError(t, src.FenceLocal(context.Background(), "u1", at))
	require.Equal(t, []time.Time{at}, inst.archived)
	info, _ := src.Snapshot(context.Background(), "u1")
	assert.True(t, info.Archived)

	require.NoError(t, src.UnfenceLocal(context.Background(), "u1"))
	assert.Equal(t, 1, inst.cleared)
	assert.Empty(t, *revived, "unfence must not restart: the move never committed")
}

func TestLiveMoveSource_should_ClearArchiveBeforeRevive_When_RestoreOwned(t *testing.T) {
	t.Parallel()
	src, inst, _, _ := newMoveSourceFixture(t)
	require.NoError(t, src.FenceLocal(context.Background(), "u1", time.Now()))
	var archivedAtRevive *time.Time
	src.Revive = func(context.Context, movespec.SessionUUID) error {
		archivedAtRevive = inst.snap.ArchivedAt
		return nil
	}
	require.NoError(t, src.RestoreOwned(context.Background(), "u1"))
	assert.Nil(t, archivedAtRevive, "revive must never see an archived session")
}

func TestLiveMoveSource_should_PropagateArchiveError_When_FenceFails(t *testing.T) {
	t.Parallel()
	src, inst, _, _ := newMoveSourceFixture(t)
	inst.archiveEr = errors.New("boom")
	assert.EqualError(t, src.FenceLocal(context.Background(), "u1", time.Now()), "boom")
}

func TestLiveMoveSource_should_DelegateQuiesceResumeAndPaneProbe(t *testing.T) {
	t.Parallel()
	src, _, q, _ := newMoveSourceFixture(t)
	res, err := src.Quiesce(context.Background(), "u1", true)
	require.NoError(t, err)
	assert.Equal(t, "abc", res.TipSHA)
	assert.Equal(t, []bool{true}, q.interrupt)
	require.NoError(t, src.ResumeAfterAbort(context.Background(), "u1"))
	assert.Equal(t, 1, q.resumed)
	q.alive = true
	alive, _ := src.PaneAlive(context.Background(), "u1")
	assert.True(t, alive)
}
