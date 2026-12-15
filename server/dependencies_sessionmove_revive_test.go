package server

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain/movespec"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/movegit"
	"github.com/tstapler/stapler-squad/session/movetranscript"
	"github.com/tstapler/stapler-squad/session/sessionmove"
)

type fakeRevivalHost struct {
	archived, found bool
	convID          string
}

func (h fakeRevivalHost) Holds(movespec.SessionUUID) (string, bool, bool) {
	return "fix-login", h.archived, h.found
}
func (fakeRevivalHost) Dir(movespec.SessionUUID) (string, bool)                   { return "/held", true }
func (h fakeRevivalHost) ConversationID(movespec.SessionUUID) string              { return h.convID }
func (fakeRevivalHost) NoteRevived(movespec.SessionUUID, movespec.TranscriptMode) {}
func (fakeRevivalHost) TargetPaths(sessionmove.FetchRequest) (string, string, error) {
	return "/repo", "", nil
}

type fakeRevivalGit struct {
	calls       []string
	inspectErr  error
	reviveErr   error
	markerSeen  func() bool // reports whether the marker exists when the worktree is touched
	markedFirst bool
}

func (g *fakeRevivalGit) InspectHeldWorktree(context.Context, string, string) (backend.CommitSHA, error) {
	g.calls = append(g.calls, "inspect")
	return "old-tip", g.inspectErr
}

func (g *fakeRevivalGit) ReviveWorktree(context.Context, movegit.ReviveInput, backend.CommitSHA) error {
	g.calls = append(g.calls, "revive")
	g.markedFirst = g.markerSeen()
	return g.reviveErr
}

func (g *fakeRevivalGit) RestoreWorktree(_ context.Context, _, _ string, oldTip backend.CommitSHA) error {
	g.calls = append(g.calls, "restore "+string(oldTip))
	return nil
}

type fakeRevivalTranscripts struct{ calls []string }

func (f *fakeRevivalTranscripts) Replace(string, sessionmove.ImportedSession) (movetranscript.PlaceResult, error) {
	f.calls = append(f.calls, "replace")
	return movetranscript.PlaceResult{OrigPath: "x.orig"}, nil
}

func (f *fakeRevivalTranscripts) Restore(_, _ string, created bool) error {
	f.calls = append(f.calls, map[bool]string{true: "remove-created", false: "restore-orig"}[created])
	return nil
}

func (f *fakeRevivalTranscripts) Finalize(string, string) error {
	f.calls = append(f.calls, "finalize-orig")
	return nil
}

func newTestRevival(t *testing.T, host fakeRevivalHost) (*liveMoveRevival, *fakeRevivalGit, *fakeRevivalTranscripts) {
	t.Helper()
	g, tr := &fakeRevivalGit{}, &fakeRevivalTranscripts{}
	r := &liveMoveRevival{Host: host, Git: g, Transcripts: tr, StateDir: t.TempDir()}
	g.markerSeen = func() bool {
		_, err := os.Stat(r.markerPath(e2eUUID))
		return err == nil
	}
	return r, g, tr
}

func reviveRequest() (sessionmove.FetchRequest, sessionmove.ImportedSession) {
	fetch := sessionmove.FetchRequest{SessionUUID: e2eUUID, Branch: e2eBranch, Tip: "new-tip", MoveID: "01J5ZZZZZZZZZZZZZZZZZZZZZZ"}
	in := sessionmove.ImportedSession{
		Projection:     movespec.InstanceProjection{SessionUUID: e2eUUID, ProgramKind: movespec.ProgramClaude, ClaudeConversationID: e2eConv},
		TranscriptPath: "/bundle/transcript.jsonl",
	}
	return fetch, in
}

func TestLiveMoveRevival_should_RefuseAndChangeNothing_When_TheConversationChangedOnTheOtherHost(t *testing.T) {
	t.Parallel()
	r, g, tr := newTestRevival(t, fakeRevivalHost{archived: true, found: true, convID: "11111111-1111-4111-8111-111111111111"})
	fetch, in := reviveRequest()

	_, err := r.Revive(context.Background(), fetch, in)

	require.ErrorContains(t, err, "conversation changed")
	assert.Empty(t, g.calls, "no git operation ran")
	assert.Empty(t, tr.calls, "no transcript was touched")
	assert.NoFileExists(t, r.markerPath(e2eUUID))
}

func TestLiveMoveRevival_should_RecordTheOldCopyBeforeTouchingIt_And_RestoreItOnFailure(t *testing.T) {
	t.Parallel()
	r, g, tr := newTestRevival(t, fakeRevivalHost{archived: true, found: true, convID: e2eConv})
	g.reviveErr = errors.New("fetch failed")
	fetch, in := reviveRequest()

	_, err := r.Revive(context.Background(), fetch, in)

	require.ErrorContains(t, err, "fetch failed")
	assert.True(t, g.markedFirst, "the marker existed before the worktree was touched")
	assert.Equal(t, []string{"inspect", "revive", "restore old-tip"}, g.calls)
	assert.Equal(t, []string{"replace", "restore-orig"}, tr.calls)
	assert.NoFileExists(t, r.markerPath(e2eUUID), "a clean rollback leaves no marker")
}

func TestLiveMoveRevival_should_RollBackFromTheMarker_And_ReportNothingPendingTwice(t *testing.T) {
	t.Parallel()
	r, g, tr := newTestRevival(t, fakeRevivalHost{archived: true, found: true, convID: e2eConv})
	fetch, in := reviveRequest()
	_, err := r.Revive(context.Background(), fetch, in)
	require.NoError(t, err)
	require.FileExists(t, r.markerPath(e2eUUID), "a revival stays pending until finalized or rolled back")

	restored, err := r.Rollback(context.Background(), e2eUUID)
	require.NoError(t, err)
	assert.True(t, restored)
	assert.Contains(t, g.calls, "restore old-tip")
	assert.Equal(t, "restore-orig", tr.calls[len(tr.calls)-1])

	again, err := r.Rollback(context.Background(), e2eUUID)
	require.NoError(t, err)
	assert.False(t, again, "nothing pending the second time")
}

func TestLiveMoveRevival_should_DropTheOldTranscriptOnlyOnFinalize(t *testing.T) {
	t.Parallel()
	r, _, tr := newTestRevival(t, fakeRevivalHost{archived: true, found: true, convID: e2eConv})
	fetch, in := reviveRequest()
	_, err := r.Revive(context.Background(), fetch, in)
	require.NoError(t, err)
	assert.NotContains(t, tr.calls, "finalize-orig")

	require.NoError(t, r.Finalize(context.Background(), e2eUUID))

	assert.Contains(t, tr.calls, "finalize-orig")
	assert.NoFileExists(t, r.markerPath(e2eUUID))
	require.NoError(t, r.Finalize(context.Background(), e2eUUID), "finalize without a pending revival is a no-op")
}

func TestLiveMoveRevival_should_HoldOnlyAnArchivedCopy(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		host fakeRevivalHost
		want bool
	}{
		{"archived", fakeRevivalHost{archived: true, found: true}, true},
		{"live", fakeRevivalHost{archived: false, found: true}, false},
		{"absent", fakeRevivalHost{}, false},
	} {
		r, _, _ := newTestRevival(t, tc.host)
		assert.Equal(t, tc.want, r.HoldsTombstone(context.Background(), e2eUUID), tc.name)
	}
}

func TestLiveMoveRevival_should_FailTheCheckWithAFix_When_TheHeldWorktreeIsDirty(t *testing.T) {
	t.Parallel()
	r, g, _ := newTestRevival(t, fakeRevivalHost{archived: true, found: true, convID: e2eConv})
	g.inspectErr = movegit.ErrWorktreeNotClean

	checks := r.PreflightRevival(context.Background(), sessionmove.PrepareRequest{SessionUUID: e2eUUID, Branch: e2eBranch})

	require.Len(t, checks, 1)
	assert.Equal(t, checkStaleWorktreeClean, checks[0].ID)
	assert.Equal(t, sessionmove.CheckFail, checks[0].Status)
	assert.True(t, checks[0].Blocking)
	assert.Contains(t, checks[0].FixHint, "/held")
}
