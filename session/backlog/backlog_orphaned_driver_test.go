package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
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

			listener.reconcileStaleWorkSessions(ctx, er)
			listener.reconcileStaleWorkSessions(ctx, er) // the resolve pass must keep the row

			open, err := er.FindOpenStuckStates(ctx)
			require.NoError(t, err)
			_, ok := backlogdto.FindOpenStuckStateFor(open, item.ID, domain.StuckReasonStaleWork)
			assert.Equal(t, tc.flagged, ok)
		})
	}
}
