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

	seen := time.Now()
	_, err = f.storage.UpdateBacklogItem(ctx, f.itemID, backlogdto.BacklogItemUpdate{PrFeedbackAddressedAt: &seen}, nil)
	require.NoError(t, err)
	checker.status = &git.PRStatus{Mergeable: "MERGEABLE", HasReviewFeedback: true, LatestFeedbackAt: seen.Add(-time.Hour)}
	f.sweep()
	assert.True(t, open(), "review feedback still standing")

	checker.status = &git.PRStatus{Mergeable: "MERGEABLE"}
	f.sweep()
	assert.False(t, open())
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
