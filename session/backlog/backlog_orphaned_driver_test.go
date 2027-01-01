package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestReconcileStaleWorkSessions_OrphanSafetyNet(t *testing.T) {
	t.Parallel()
	silentFor := func(d time.Duration) DriverlessProbe {
		return func(string) (time.Time, bool) { return time.Now().Add(-d), true }
	}
	cases := []struct {
		name        string
		progressAgo time.Duration
		probe       DriverlessProbe
		wake        bool
		flagged     bool
	}{
		{name: "driverless and silent 51m", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), flagged: true},
		{name: "driverless but output 10m ago", progressAgo: 55 * time.Minute, probe: silentFor(10 * time.Minute)},
		{name: "driverless but progress reported 10m ago", progressAgo: 10 * time.Minute, probe: silentFor(51 * time.Minute)},
		{name: "has a driver", progressAgo: 55 * time.Minute, probe: func(string) (time.Time, bool) { return time.Time{}, false }},
		{name: "unwired", progressAgo: 55 * time.Minute},
		{name: "waiting on a scheduled wake", progressAgo: 55 * time.Minute, probe: silentFor(51 * time.Minute), wake: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			er := storage.Repo
			item := newStaleWorkTestItemWithAge(t, storage, er, tc.progressAgo, "")
			if tc.wake {
				sessions, err := storage.ListItemSessions(ctx, item.ID)
				require.NoError(t, err)
				at := time.Now().Add(time.Hour)
				action, err := domain.NewWakeAction(domain.WakeActionSteerText, "x")
				require.NoError(t, err)
				_, _, err = er.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
					OwnerSessionUUID: sessions[0].SessionUUID,
					Spec:             domain.AtSpec{At: at},
					Action:           action,
					NextFireAt:       &at,
				})
				require.NoError(t, err)
			}
			listener := NewBacklogLifecycleListener(storage)
			listener.SetDriverlessProbe(tc.probe)
			notifier := &sessiontest.FakeNotifier{}
			listener.SetNotifier(notifier)

			listener.reconcileStaleWorkSessions(ctx, er)
			listener.reconcileStaleWorkSessions(ctx, er) // the resolve pass must keep the row

			open, err := er.FindOpenStuckStates(ctx)
			require.NoError(t, err)
			_, ok := backlogdto.FindOpenStuckStateFor(open, item.ID, domain.StuckReasonStaleWork)
			assert.Equal(t, tc.flagged, ok)
			assert.Empty(t, notifier.Calls, "the early row must not notify, which would start remediation")
		})
	}
}

func TestWorkSessionAwaitsAgent(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		mutate func(ctx context.Context, t *testing.T, storage *session.Storage, itemID, itemSessionID, sessionUUID string)
		want   bool
	}{
		{name: "open work session of an in_progress item", want: true},
		{name: "item in review", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, itemID, _, _ string) {
			id, err := uuid.Parse(itemID)
			require.NoError(t, err)
			require.NoError(t, s.Repo.Client.BacklogItem.UpdateOneID(id).SetStatus(string(domain.BacklogStatusReview)).Exec(ctx))
		}},
		{name: "deliberately stopped", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, _, itemSessionID, _ string) {
			id, err := uuid.Parse(itemSessionID)
			require.NoError(t, err)
			require.NoError(t, s.Repo.Client.ItemSession.UpdateOneID(id).SetEndedAt(time.Now()).SetEndReason(domain.EndReasonKilled).Exec(ctx))
		}},
		{name: "waiting on a wake", mutate: func(ctx context.Context, t *testing.T, s *session.Storage, _, _, sessionUUID string) {
			at := time.Now().Add(time.Hour)
			action, err := domain.NewWakeAction(domain.WakeActionSteerText, "x")
			require.NoError(t, err)
			_, _, err = s.Repo.CreateWakeTrigger(ctx, domain.CreateWakeTriggerInput{
				OwnerSessionUUID: sessionUUID, Spec: domain.AtSpec{At: at}, Action: action, NextFireAt: &at,
			})
			require.NoError(t, err)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage, cleanup := createTestStorage(t)
			defer cleanup()
			ctx := context.Background()
			item := newStaleWorkTestItemWithAge(t, storage, storage.Repo, time.Minute, "")
			sessions, err := storage.ListItemSessions(ctx, item.ID)
			require.NoError(t, err)
			if tc.mutate != nil {
				tc.mutate(ctx, t, storage, item.ID, sessions[0].ID, sessions[0].SessionUUID)
			}
			assert.Equal(t, tc.want, WorkSessionAwaitsAgent(ctx, storage, sessions[0].SessionUUID))
		})
	}
	t.Run("unknown session", func(t *testing.T) {
		t.Parallel()
		storage, cleanup := createTestStorage(t)
		defer cleanup()
		assert.False(t, WorkSessionAwaitsAgent(context.Background(), storage, "nope"))
	})
}
