package session

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/ent"
)

func newEndableItemSession(t *testing.T) (*EntRepository, context.Context, string) {
	t.Helper()
	repo, cleanup := createTestEntRepository(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	item, err := repo.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "end", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	return repo, ctx, newItemSession(t, repo, ctx, item.ID, uuid.NewString(), "triage")
}

// A sweep must never see ended_at without its reason, so a failing reason write
// leaves the row open.
func TestUpdateItemSessionEnded_should_WriteNothing_When_TheReasonWriteFails(t *testing.T) {
	t.Parallel()
	repo, ctx, id := newEndableItemSession(t)
	boom := errors.New("boom")
	repo.Client.ItemSession.Use(func(next ent.Mutator) ent.Mutator {
		return ent.MutateFunc(func(ctx context.Context, m ent.Mutation) (ent.Value, error) {
			if _, ok := m.Field("end_reason"); ok {
				return nil, boom
			}
			return next.Mutate(ctx, m)
		})
	})

	require.ErrorIs(t, repo.UpdateItemSessionEndedWithReason(ctx, id, time.Now(), "shutdown"), boom)

	row, err := repo.Client.ItemSession.Get(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	assert.Nil(t, row.EndedAt)
}

func TestUpdateItemSessionEnded_should_RefineUnknownOnlyInsideTheWindow_When_ALaterReasonArrives(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		after time.Duration
		want  string
	}{
		"inside":  {domain.EndReasonRefineWindow - time.Second, domain.EndReasonCrash},
		"outside": {domain.EndReasonRefineWindow + time.Second, domain.EndReasonUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, ctx, id := newEndableItemSession(t)
			end := time.Now().Add(-time.Hour)
			require.NoError(t, repo.UpdateItemSessionEnded(ctx, id, end))

			require.NoError(t, repo.UpdateItemSessionEndedWithReason(ctx, id, end.Add(tc.after), domain.EndReasonCrash))

			row, err := repo.Client.ItemSession.Get(ctx, uuid.MustParse(id))
			require.NoError(t, err)
			assert.Equal(t, tc.want, row.EndReason)
			assert.WithinDuration(t, end, *row.EndedAt, time.Second)
		})
	}
}

func TestReopenItemSessionAfterRelaunch_should_ClearOnlyAnEarlierProcessExit_When_Relaunched(t *testing.T) {
	t.Parallel()
	now := time.Now()
	for name, tc := range map[string]struct {
		reason   string
		endedAt  time.Time
		reopened bool
	}{
		"exit before the relaunch": {domain.EndReasonCrash, now.Add(-time.Minute), true},
		"exit after the relaunch":  {domain.EndReasonCrash, now.Add(time.Minute), false},
		"turn cap decision":        {domain.EndReasonTurnCap, now.Add(-time.Minute), false},
		"producer reason":          {"parse_error", now.Add(-time.Minute), false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repo, ctx, id := newEndableItemSession(t)
			require.NoError(t, repo.UpdateItemSessionEndedWithReason(ctx, id, tc.endedAt, tc.reason))

			require.NoError(t, repo.ReopenItemSessionAfterRelaunch(ctx, id, now))

			row, err := repo.Client.ItemSession.Get(ctx, uuid.MustParse(id))
			require.NoError(t, err)
			if tc.reopened {
				assert.Nil(t, row.EndedAt)
				assert.Empty(t, row.EndReason)
			} else {
				assert.NotNil(t, row.EndedAt)
				assert.Equal(t, tc.reason, row.EndReason)
			}
		})
	}
}
