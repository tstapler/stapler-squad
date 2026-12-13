package backlog

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/internal/sessiontest"
)

func TestConsecutiveTriageParseErrors_should_StopAtFirstOtherEndReason(t *testing.T) {
	t.Parallel()
	now := time.Now()
	mk := func(age time.Duration, reason string) backlogdto.ItemSessionSummary {
		return backlogdto.ItemSessionSummary{Role: instance.SessionRoleTriage, EndReason: reason, CreatedAt: now.Add(-age)}
	}
	sessions := []backlogdto.ItemSessionSummary{
		mk(4*time.Hour, TriageEndReasonParseError), mk(3*time.Hour, ""), mk(2*time.Hour, TriageEndReasonParseError), mk(time.Hour, TriageEndReasonParseError),
	}
	assert.Equal(t, 2, consecutiveTriageParseErrors(sessions))
	assert.Equal(t, 1, consecutiveTriageParseErrors(sessions[:3]))
}

func TestRetryOrphanedTriage_ParseErrorCapReached_SkipsRetry(t *testing.T) {
	t.Parallel()
	storage, cleanup := createTestStorage(t)
	defer cleanup()
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "parse error item", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	for i := 0; i < MaxConsecutiveTriageParseErrors; i++ {
		is, createErr := storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
			ItemID: item.ID, SessionUUID: "headless-triage-" + uuid.New().String(), SessionRole: instance.SessionRoleTriage,
		})
		require.NoError(t, createErr)
		require.NoError(t, storage.UpdateItemSessionEndedWithReason(ctx, is.ID, time.Now(), TriageEndReasonParseError))
	}

	listener := NewBacklogLifecycleListener(storage)
	notifier := &sessiontest.FakeNotifier{}
	listener.SetNotifier(notifier)
	respawner := newFakeTriageRespawner()
	listener.SetTriageRespawner(respawner)

	listener.retryOrphanedTriageWithBackoffGate(ctx, item.ID, item.Title)
	listener.retryOrphanedTriageWithBackoffGate(ctx, item.ID, item.Title)

	assert.Empty(t, respawner.calls, "auto-respawn must be skipped")
	assert.Equal(t, []string{"Auto-triage stopped"}, notifier.Titles(), "notified exactly once per failing session")
}
