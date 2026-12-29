package backlogsvc

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/markerstore"
)

// promptTick runs one sweep on a fresh service over the same storage: the
// in-memory cooldown is gone, as after a restart, so only the durable state and
// the session's quiet time decide. It returns how many prompts were delivered.
func promptTick(t *testing.T, storage *session.Storage, itemID string, idle time.Duration) (int, []*events.Event) {
	t.Helper()
	stopper := &svctest.MockSessionStopper{
		LiveUUIDs: map[string]bool{activeSessionUUIDPrimary: true},
		StaleFor:  map[string]time.Duration{activeSessionUUIDPrimary: idle},
	}
	svc := NewBacklogService(storage, &mockSessionCreator{}, nil, nil, nil, nil)
	svc.SetSessionStopper(stopper)
	steerer := &mockSessionSteerer{programs: map[string]string{activeSessionUUIDPrimary: "claude"}, steerErr: map[string]error{}}
	svc.SetSessionSteerer(steerer)
	bus := events.NewEventBus(16)
	svc.SetEventBus(bus)
	ch, _ := bus.Subscribe(t.Context())
	require.NoError(t, svc.AutoReopenForPRFix(t.Context(), itemID, ciOnlyFixContext))
	return len(steerer.steerCalls), drainNotifications(ch)
}

func TestAutoReopenForPRFix_should_RepromptIdleSessionUpToTheCapThenSurfaceOnce(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)

	for i := range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour)
		require.Equal(t, 1, sent, "prompt %d", i+1)
	}

	sent, notes := promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent, "cap reached")
	require.Len(t, notes, 1)
	row, open, err := storage.UnresolvedStuckState(t.Context(), itemID, domain.StuckReasonSteerFailed)
	require.NoError(t, err)
	require.True(t, open)
	assert.Contains(t, row.Context, "prompted 3 times")

	sent, notes = promptTick(t, storage, itemID, time.Hour)
	assert.Zero(t, sent)
	assert.Empty(t, notes, "the owner is told once")
}

func TestAutoReopenForPRFix_should_NotReprompt_When_SessionIsStillProducingOutput(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	require.Equal(t, 1, sent)

	sent, _ = promptTick(t, storage, itemID, time.Minute)
	assert.Zero(t, sent)
}

func TestAutoReopenForPRFix_should_PromptAgain_When_ThePRRecoveredSinceTheCap(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	itemID := createPRPendingItemWithActiveSession(t, storage, activeSessionUUIDPrimary)
	for range 3 {
		sent, _ := promptTick(t, storage, itemID, time.Hour)
		require.Equal(t, 1, sent)
	}

	storage.RecordFlowMarker(t.Context(), itemID, markerstore.FlowMarkerPRFixPrompt,
		markerstore.PRFixPromptResetPrefix+"1", 42)

	sent, _ := promptTick(t, storage, itemID, time.Hour)
	assert.Equal(t, 1, sent)
}
