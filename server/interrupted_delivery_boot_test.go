package server

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

// seedPendingDelivery stores a keystroke answer a dead process left in state pending.
func seedPendingDelivery(t *testing.T, storage *session.Storage) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	payload, err := domain.NewQuestionPayload([]domain.Question{{Text: "Which cache?", Header: "Cache", Options: []domain.Option{{Label: "Redis"}, {Label: "Other"}}}})
	require.NoError(t, err)
	gr, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: "boot-s1", Source: domain.QuestionSourceHook,
		AskerSessionUUID: "boot-s1", Payload: payload, HookCallID: domain.HookCallID("toolu_" + uuid.NewString()),
		DeliveryRoute: domain.DeliveryRouteLiveKeystroke,
	})
	require.NoError(t, err)
	row, err := storage.CreateMirroredGuidanceRequest(ctx, gr, 0)
	require.NoError(t, err)
	id := uuid.MustParse(row.ID)
	moved, err := storage.SetGuidanceDelivery(ctx, id, domain.DeliveryRouteLiveKeystroke, domain.DeliveryStatePending, 1)
	require.NoError(t, err)
	require.True(t, moved)
	return id
}

func deliveryStateOf(t *testing.T, storage *session.Storage, id uuid.UUID) domain.DeliveryState {
	t.Helper()
	row, err := storage.GetGuidanceRequest(context.Background(), id)
	require.NoError(t, err)
	return row.DeliveryState
}

// The sweep needs the guidance rows and nothing else: not a session service.
func TestFailInterruptedGuidanceDeliveries_should_NeedOnlyStorage(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	deps, err := BuildDependencies()
	require.NoError(t, err)
	id := seedPendingDelivery(t, deps.Storage)

	failInterruptedGuidanceDeliveries(&ServerDependencies{Storage: deps.Storage})

	assert.Equal(t, domain.DeliveryStateFailed, deliveryStateOf(t, deps.Storage, id))
	failInterruptedGuidanceDeliveries(&ServerDependencies{}) // no storage: nothing to do
}

func TestWireDepsIntoServer_should_FailInterruptedDeliveries_When_Booted(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	deps, err := BuildDependencies()
	require.NoError(t, err)
	id := seedPendingDelivery(t, deps.Storage)

	newShutdownOnCleanupServer(t, "localhost:0", deps)

	assert.Equal(t, domain.DeliveryStateFailed, deliveryStateOf(t, deps.Storage, id))
}
