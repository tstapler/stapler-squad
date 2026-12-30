package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/git"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

// Only a mergeable PR with finished CI refunds the prompt cap, and only once.
func TestReconcilePRPending_should_ResetThePromptBudget_OnlyWhen_PRRecovered(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	ctx := context.Background()
	f.storage.RecordFlowMarker(ctx, f.itemID, markerstore.FlowMarkerPRFixPrompt, "session|sig|1", 1)
	values := func() []string {
		markers, err := f.storage.ListFlowMarkersForItem(ctx, f.itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
		require.NoError(t, err)
		out := make([]string, len(markers))
		for i, m := range markers {
			out[i] = m.Value
		}
		return out
	}

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE", CIPending: true}
	f.sweep()
	require.Len(t, values(), 1, "running CI is not a recovery")

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
	f.sweep()
	f.sweep()
	got := values()
	require.Len(t, got, 2)
	assert.Contains(t, got[1], markerstore.PRFixPromptResetPrefix)
}

func TestReconcilePRPending_should_KeepSteerFailedOpen_Until_ThePRIsClean(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	ctx := context.Background()
	_, err := f.storage.MarkStuck(ctx, f.itemID, domain.StuckReasonSteerFailed, domain.BacklogStatusPRPending, "cap")
	require.NoError(t, err)
	f.storage.RecordFlowMarker(ctx, f.itemID, markerstore.FlowMarkerPRFixPrompt, "session|sig|1", 1)
	open := func() bool {
		_, isOpen, err := f.storage.UnresolvedStuckState(ctx, f.itemID, domain.StuckReasonSteerFailed)
		require.NoError(t, err)
		return isOpen
	}

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE", CIPending: true}
	f.sweep()
	assert.True(t, open(), "CI still running")

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE", HasReviewFeedback: true, LatestFeedbackAt: time.Now()}
	f.spawner.err = ErrPRFixPromptHeld
	f.sweep()
	assert.True(t, open(), "undelivered feedback")
	require.Len(t, promptMarkers(t, f), 1, "undelivered feedback must not reset the cap")

	seen := time.Now()
	_, err = f.storage.UpdateBacklogItem(ctx, f.itemID, backlogdto.BacklogItemUpdate{PrFeedbackAddressedAt: &seen}, nil)
	require.NoError(t, err)
	checker.status.LatestFeedbackAt = seen.Add(-time.Hour)
	f.sweep()
	assert.False(t, open(), "an addressed standing comment is a recovery")
	got := promptMarkers(t, f)
	require.Len(t, got, 2)
	assert.Contains(t, got[1], markerstore.PRFixPromptResetPrefix)
}

func promptMarkers(t *testing.T, f *landedPR) []string {
	t.Helper()
	markers, err := f.storage.ListFlowMarkersForItem(context.Background(), f.itemID, markerstore.FlowMarkerPRFixPrompt, time.Time{}, time.Now().Add(time.Hour))
	require.NoError(t, err)
	out := make([]string, len(markers))
	for i, m := range markers {
		out[i] = m.Value
	}
	return out
}

// A held prompt never reached the session, so its feedback stays unaddressed.
func TestReconcilePRPending_should_NotAdvanceTheFeedbackWatermark_When_ThePromptIsHeld(t *testing.T) {
	t.Parallel()
	for name, spawner := range map[string]*fakePRFixSpawner{
		"active session":           {err: ErrPRFixPromptHeld, hasActiveWorkSession: &backlogdto.ItemSessionSummary{}},
		"session appears at spawn": {err: ErrPRFixPromptHeld},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			t.Cleanup(cleanup)
			ctx := context.Background()
			item := newPRPendingTestItem(t, storage, 152)
			listener := NewBacklogLifecycleListener(storage)
			overridePRPendingChecker(t, listener, &fakePRPendingChecker{
				status: &git.PRStatus{HasReviewFeedback: true, LatestFeedbackAt: time.Now()},
			})
			listener.SetPRFixSpawner(spawner)

			listener.ReconcilePRPending(ctx, storage.Repo)

			require.True(t, spawner.spawnCalled)
			fetched, err := storage.GetBacklogItem(ctx, item.ID)
			require.NoError(t, err)
			assert.Nil(t, fetched.PrFeedbackAddressedAt)
		})
	}
}

// Only a comment-only prompt is tagged with the authors of the new comments.
func TestReconcilePRPending_should_TagCommentAuthors_OnlyWhen_CommentsAreTheOnlyProblem(t *testing.T) {
	t.Parallel()
	const comments = `"comments":[
		{"author":{"login":"old"},"body":"please rename this thing","createdAt":"2026-01-01T00:00:00Z"},
		{"author":{"login":"ci-bot"},"body":"coverage changed on this push","createdAt":"2026-03-01T00:00:00Z"}]`
	for name, tc := range map[string]struct {
		checks string
		extra  string
		want   []string
	}{
		"comments only":          {checks: `[]`, want: []string{"ci-bot"}},
		"with failing CI":        {checks: `[{"name":"test","conclusion":"FAILURE"}]`},
		"with a conflict":        {checks: `[]`, extra: `"mergeStateStatus":"DIRTY",`},
		"with changes requested": {checks: `[]`, extra: `"reviews":[{"state":"CHANGES_REQUESTED","author":{"login":"lead"}}],`},
		"with a review comment":  {checks: `[]`, want: []string{"ci-bot", "lead"}, extra: `"reviews":[{"state":"COMMENTED","author":{"login":"lead"},"body":"this loop looks unbounded","submittedAt":"2026-03-02T00:00:00Z"}],`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, err := git.ParsePRStatusPayload([]byte(`{"mergeable":"MERGEABLE",` + tc.extra + `"statusCheckRollup":` + tc.checks + `,` + comments + `}`))
			require.NoError(t, err)
			storage, cleanup := createTestStorage(t)
			t.Cleanup(cleanup)
			ctx := context.Background()
			item := newPRPendingTestItem(t, storage, 153)
			addressed := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC)
			_, err = storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PrFeedbackAddressedAt: &addressed}, nil)
			require.NoError(t, err)
			listener := NewBacklogLifecycleListener(storage)
			overridePRPendingChecker(t, listener, &fakePRPendingChecker{status: status})
			spawner := &fakePRFixSpawner{}
			listener.SetPRFixSpawner(spawner)

			listener.ReconcilePRPending(ctx, storage.Repo)

			require.True(t, spawner.spawnCalled)
			assert.Equal(t, tc.want, spawner.commentAuthors)
		})
	}
}

// A healthy PR refunds the CI cap but leaves comments handed to the owner flagged.
func TestReconcilePRPending_should_KeepASpentCommentCapOpen_When_ThePRIsClean(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	ctx := context.Background()
	_, err := f.storage.MarkStuck(ctx, f.itemID, domain.StuckReasonSteerFailed, domain.BacklogStatusPRPending,
		markerstore.CommentPromptCapContext+" on PR #1: x")
	require.NoError(t, err)

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
	f.sweep()

	_, open, err := f.storage.UnresolvedStuckState(ctx, f.itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	assert.True(t, open)
}

// Recovery refunds the CI cap, so its line must go while the comment handoff stays.
func TestReconcilePRPending_should_DropOnlyTheCICap_When_ThePRIsClean(t *testing.T) {
	t.Parallel()
	checker := failingCIChecker()
	f := newLandedPR(t, checker, intoReleaseBranch)
	ctx := context.Background()
	comment := markerstore.CommentPromptCapContext + " on PR #1: x"
	_, err := f.storage.MarkStuck(ctx, f.itemID, domain.StuckReasonSteerFailed, domain.BacklogStatusPRPending,
		comment+"\n"+markerstore.PromptCapContext+" for PR #1: y")
	require.NoError(t, err)

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
	f.sweep()

	row, open, err := f.storage.UnresolvedStuckState(ctx, f.itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	require.True(t, open)
	assert.Equal(t, comment, row.Context)
}
