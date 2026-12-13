package triage

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// A finished run releases its reservation before the item is Ready, so a new
// TriggerTriage may reserve while the old goroutine is still winding down. The
// old goroutine's exit must not drop that newer reservation.
func TestTriggerTriage_should_KeepANewerReservation_When_TheFinishedRunExits(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	deps := stubDeps(t, storage)
	var h *TriageHandlers
	reservedByNewer := false
	// Auto-spawn runs after the release, standing in for the moment a newer call arrives.
	deps.SpawnSessionFromItem = func(_ context.Context, req *connect.Request[sessionv1.SpawnSessionFromItemRequest]) (*connect.Response[sessionv1.SpawnSessionFromItemResponse], error) {
		_, held := h.triageInFlight.LoadOrStore(req.Msg.ItemId, struct{}{})
		reservedByNewer = !held
		return nil, errors.New("stop after reserving")
	}
	h = New(deps)
	h.SetHeadlessPool(&fakeHeadlessPool{response: `{"summary":"s","acceptance_criteria":[{"index":0,"text":"go test ./... passes","status":"pending"}]}`})
	done := make(chan struct{})
	h.SetTriageCompleteHook(func(string) { close(done) })
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "reserved twice", Status: string(domain.BacklogStatusIdea), RepoPath: t.TempDir(), AutoSpawnSession: true,
	})
	require.NoError(t, err)

	_, err = h.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	require.NoError(t, err)
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("triage goroutine did not finish")
	}

	require.True(t, reservedByNewer, "the finished run must have released before auto-spawn")
	assert.True(t, h.IsTriageLive(item.ID), "the newer reservation must survive the old run's exit")
}
