package backlog

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

type countingStaleRemediator struct{ calls chan string }

func (r countingStaleRemediator) RemediateStaleWorkSession(_ context.Context, itemID string) error {
	r.calls <- itemID
	return nil
}

// endedWorkItem is an in_progress item whose only work session ended with reason, ago in the past.
func endedWorkItem(t *testing.T, storage *session.Storage, reason string, ago time.Duration) string {
	t.Helper()
	ctx := context.Background()
	item := newStaleWorkTestItem(t, storage, storage.Repo)
	sessions, err := storage.ListItemSessions(ctx, item.ID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	require.NoError(t, storage.UpdateItemSessionEndedWithReason(ctx, sessions[0].ID, time.Now().Add(-ago), reason)) //nolint:silenttransition test
	return item.ID
}

func TestReconcileStaleWorkSessions_should_FlagOnceAndNeverRespawn_When_WorkWasStopped(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	er := storage.Repo
	itemID := endedWorkItem(t, storage, domain.EndReasonKilled, time.Hour)

	listener := NewBacklogLifecycleListener(storage)
	notifier := &sessiontest.FakeNotifier{}
	listener.SetNotifier(notifier)
	remediator := countingStaleRemediator{calls: make(chan string, 8)}
	listener.SetStaleWorkRemediator(remediator)

	for range 3 {
		listener.reconcileStaleWorkSessions(ctx, er)
	}

	open, err := er.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, itemID, open[0].ItemID)
	assert.Equal(t, domain.StuckReasonStaleWork, open[0].Reason)
	assert.Equal(t, []string{"Work session was stopped"}, notifier.Titles())
	assert.Never(t, func() bool { return len(remediator.calls) > 0 }, 200*time.Millisecond, 20*time.Millisecond)

	// A new work session means someone picked the item up again.
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: uuid.NewString(), SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	listener.reconcileStaleWorkSessions(ctx, er)
	open, err = er.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	assert.Empty(t, open)
}

func TestReconcileStaleWorkSessions_should_KeepTheRow_When_TheClaimLookupFails(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	er := storage.Repo
	endedWorkItem(t, storage, domain.EndReasonKilled, time.Hour)
	var failLookup atomic.Bool
	er.Client.BacklogStatusEvent.Intercept(ent.InterceptFunc(func(next ent.Querier) ent.Querier {
		return ent.QuerierFunc(func(ctx context.Context, q ent.Query) (ent.Value, error) {
			if failLookup.Load() {
				return nil, errors.New("database is locked")
			}
			return next.Query(ctx, q)
		})
	}))
	listener := NewBacklogLifecycleListener(storage)
	notifier := &sessiontest.FakeNotifier{}
	listener.SetNotifier(notifier)
	listener.reconcileStaleWorkSessions(ctx, er)

	failLookup.Store(true)
	listener.reconcileStaleWorkSessions(ctx, er)
	open, err := er.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	assert.Len(t, open, 1, "an unreadable claim time says nothing about whether work resumed")

	failLookup.Store(false)
	listener.reconcileStaleWorkSessions(ctx, er)
	assert.Equal(t, []string{"Work session was stopped"}, notifier.Titles())
}

// A re-claim (an epic's integration rerun, or a user restart) precedes its session row.
func TestReconcileStaleWorkSessions_should_NotFlag_When_ItemWasJustClaimedAgain(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	itemID := endedWorkItem(t, storage, domain.EndReasonKilled, time.Hour)
	for _, to := range []domain.BacklogStatus{domain.BacklogStatusReview, domain.BacklogStatusInProgress} {
		_, err := storage.RawTransitionBacklogItemStatus(ctx, itemID, to, nil, instance.TriggeredBySystem)
		require.NoError(t, err)
	}

	NewBacklogLifecycleListener(storage).reconcileStaleWorkSessions(ctx, storage.Repo)

	open, err := storage.Repo.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	assert.Empty(t, open)
}

func TestReconcileStaleWorkSessions_should_NotFlag_When_EndedWorkWasNotAStop(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		reason string
		ago    time.Duration
	}{
		"within the respawn grace": {domain.EndReasonKilled, time.Second},
		"clean exit":               {domain.EndReasonClean, time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			endedWorkItem(t, storage, tc.reason, tc.ago)

			NewBacklogLifecycleListener(storage).reconcileStaleWorkSessions(context.Background(), storage.Repo)

			open, err := storage.Repo.FindOpenStuckStates(context.Background())
			require.NoError(t, err)
			assert.Empty(t, open)
		})
	}
}
