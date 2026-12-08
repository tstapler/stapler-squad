package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// onePollInterval mirrors the 60s reconcile ticker in server/dependencies_backlog.go.
const onePollInterval = 60 * time.Second

func endReasonFixture(t *testing.T, role string) (*BacklogLifecycleListener, *backlogdto.ItemSessionSummary, string) {
	t.Helper()
	storage, cleanup := createTestStorage(t)
	t.Cleanup(cleanup)
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:              "end reason",
		AcceptanceCriteria: `[]`,
		Priority:           1,
		Status:             string(domain.BacklogStatusInProgress),
	})
	require.NoError(t, err)

	sessionUUID := uuid.New().String()
	is, err := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessionUUID,
		SessionRole: role,
	})
	require.NoError(t, err)
	return NewBacklogLifecycleListener(storage), &is, sessionUUID
}

// An exit of any role, for any raw lifecycle reason, leaves a closed end_reason
// and an ended_at stamped at the exit (within one poll interval), not later.
func TestOnSessionExited_RecordsEndReasonAndEndedAt_AllRoles(t *testing.T) {
	t.Parallel()
	closed := map[string]bool{
		domain.EndReasonClean: true, domain.EndReasonCrash: true, domain.EndReasonKilled: true,
		domain.EndReasonTurnCap: true, domain.EndReasonIdleTimeout: true, domain.EndReasonUnknown: true,
	}
	roles := []string{"work", "review", "triage"}
	raws := []string{"operator-destroy", "dead-pane-exited-normally", "dead-pane-crashed: sig 9", "reconcile-session-missing", "pty-eof", ""}

	for _, role := range roles {
		for _, raw := range raws {
			t.Run(role+"/"+raw, func(t *testing.T) {
				t.Parallel()
				l, is, sessionUUID := endReasonFixture(t, role)

				before := time.Now()
				l.onSessionExited(sessionUUID, domain.ClassifyLifecycleExitReason(raw))

				got, err := l.storage.GetItemSessionBySessionUUID(context.Background(), sessionUUID)
				require.NoError(t, err)
				require.Equal(t, is.ID, got.ID)
				require.NotEmpty(t, got.EndReason)
				require.True(t, closed[got.EndReason], "end_reason %q not in closed set", got.EndReason)
				require.NotNil(t, got.EndedAt)
				gap := got.EndedAt.Sub(before)
				require.GreaterOrEqual(t, gap, time.Duration(0))
				require.Less(t, gap, onePollInterval)
			})
		}
	}
}

// A killed session records "killed" and an ended_at at the kill, not at a later
// archival write.
func TestOnSessionExited_KilledSession_EndedAtIsKillTime(t *testing.T) {
	t.Parallel()
	l, _, sessionUUID := endReasonFixture(t, "work")

	before := time.Now()
	l.onSessionExited(sessionUUID, domain.ClassifyLifecycleExitReason("operator-destroy"))
	l.storage.UpdateItemSessionEnded(context.Background(), mustItemSessionID(t, l, sessionUUID), before.Add(time.Hour)) //nolint:errcheck,silenttransition simulating a late archival sweep

	got, err := l.storage.GetItemSessionBySessionUUID(context.Background(), sessionUUID)
	require.NoError(t, err)
	require.Equal(t, domain.EndReasonKilled, got.EndReason)
	require.NotNil(t, got.EndedAt)
	require.Less(t, got.EndedAt.Sub(before), onePollInterval, "a later plain write must not move ended_at")
}

// A specific reason written by an earlier path survives the exit event and any
// later generic tombstone write.
func TestOnSessionExited_DoesNotClobberExistingReason(t *testing.T) {
	t.Parallel()
	l, is, sessionUUID := endReasonFixture(t, "work")
	ctx := context.Background()

	first := time.Now().Add(-time.Minute)
	require.NoError(t, l.storage.UpdateItemSessionEndedWithReason(ctx, is.ID, first, "idle_wait_loop_escalation"))

	l.onSessionExited(sessionUUID, domain.EndReasonClean)
	require.NoError(t, l.storage.UpdateItemSessionEnded(ctx, is.ID, time.Now())) //nolint:silenttransition test

	got, err := l.storage.GetItemSessionBySessionUUID(ctx, sessionUUID)
	require.NoError(t, err)
	require.Equal(t, "idle_wait_loop_escalation", got.EndReason)
	require.WithinDuration(t, first, *got.EndedAt, time.Second)
}

// An unclassified write is later refined by a specific one.
func TestUpdateItemSessionEnded_UnknownIsRefinedBySpecificReason(t *testing.T) {
	t.Parallel()
	l, is, _ := endReasonFixture(t, "review")
	ctx := context.Background()

	require.NoError(t, l.storage.UpdateItemSessionEnded(ctx, is.ID, time.Now())) //nolint:silenttransition test
	require.NoError(t, l.storage.UpdateItemSessionEndedWithReason(ctx, is.ID, time.Now(), domain.EndReasonCrash))

	got, err := l.storage.GetItemSessionBySessionUUID(ctx, is.SessionUUID)
	require.NoError(t, err)
	require.Equal(t, domain.EndReasonCrash, got.EndReason)
}

func mustItemSessionID(t *testing.T, l *BacklogLifecycleListener, sessionUUID string) string {
	t.Helper()
	is, err := l.storage.GetItemSessionBySessionUUID(context.Background(), sessionUUID)
	require.NoError(t, err)
	return is.ID
}
