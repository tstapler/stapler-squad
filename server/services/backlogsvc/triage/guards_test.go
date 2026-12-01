package triage

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/sessionports"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

func newGuardItem(t *testing.T, storage *session.Storage, status domain.BacklogStatus) *backlogdto.BacklogItemData {
	t.Helper()
	item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
		Title: "guarded item", Status: string(status), RepoPath: t.TempDir(),
	})
	require.NoError(t, err)
	return item
}

// The reservation must refuse on its own: the orphan tombstone only sees persisted
// rows, so two calls can both pass it before either has written one.
func TestTriggerTriage_should_Refuse_When_AnotherCallHoldsTheInFlightReservation(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	h := New(Deps{
		Storage:     storage,
		ShutdownCtx: t.Context(),
		TombstoneOrphanTriageSessions: func(context.Context, string, string, []backlogdto.ItemSessionSummary) error {
			return nil
		},
	})
	item := newGuardItem(t, storage, domain.BacklogStatusIdea)
	h.triageInFlight.Store(item.ID, struct{}{})

	_, err := h.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))

	assert.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
	assert.True(t, h.IsTriageLive(item.ID), "a refused call must not release the holder's reservation")
}

func TestTriageAndReReview_should_RefuseTheWrongStatus(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	h := newTestHandlers(t, storage)
	item := newGuardItem(t, storage, domain.BacklogStatusInProgress)

	_, triageErr := h.TriggerTriage(t.Context(), connect.NewRequest(&sessionv1.TriggerTriageRequest{ItemId: item.ID}))
	_, reviewErr := h.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: item.ID}))

	assert.ErrorContains(t, triageErr, "status to trigger triage")
	assert.ErrorContains(t, reviewErr, "status to re-trigger review")
}

type recordingCreator struct{ opts []domain.SessionSpawnOptions }

func (r *recordingCreator) CreateDirectorySession(_ context.Context, _ string, opts domain.SessionSpawnOptions) (*instance.Instance, error) {
	r.opts = append(r.opts, opts)
	return nil, errors.New("stop after recording")
}

func TestTriggerReReview_should_SpawnHiddenAndKillOnlyOwnPanes(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	creator := &recordingCreator{}
	stopper := &svctest.MockSessionStopper{}
	h := New(Deps{
		Storage:           storage,
		ShutdownCtx:       t.Context(),
		SessionCreator:    creator,
		SessionStopper:    func() sessionports.SessionStopper { return stopper },
		AutonomousStarter: func() sessionports.AutonomousDriverStarter { return nil },
		GetWorkSessionDiffTruncated: func(context.Context, string, *backlogdto.ItemSessionSummary) (string, bool) {
			return "", false
		},
	})
	item := newGuardItem(t, storage, domain.BacklogStatusReview)
	_, err := storage.CreateItemSession(t.Context(), backlogdto.ItemSessionData{
		ItemID: item.ID, SessionUUID: "own-work-session", SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)

	_, err = h.TriggerReReview(t.Context(), connect.NewRequest(&sessionv1.TriggerReReviewRequest{ItemId: item.ID}))

	require.ErrorContains(t, err, "stop after recording")
	require.Len(t, creator.opts, 1)
	assert.True(t, creator.opts[0].Hidden, "a re-review session is hidden")
	assert.Equal(t, [][]string{{"own-work-session"}}, stopper.KillByTitleAllowed)
}
