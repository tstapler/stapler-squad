package backlogsvc

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

var planFlagCases = []struct {
	name       string
	skip, auto bool
}{
	{name: "skip_planning", skip: true},
	{name: "auto_approve_plan", auto: true},
}

func TestCreateBacklogItem_should_RequireOwner_When_PlanDecisionIsSkipped(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	owner := middleware.ContextWithOwnerSession(context.Background())

	for _, tc := range planFlagCases {
		req := func() *connect.Request[sessionv1.CreateBacklogItemRequest] {
			return connect.NewRequest(&sessionv1.CreateBacklogItemRequest{
				Title: tc.name, SkipTriage: true, SkipPlanning: tc.skip, AutoApprovePlan: tc.auto,
			})
		}
		_, err := svc.CreateBacklogItem(context.Background(), req())
		assert.True(t, middleware.IsOwnerSignInRequired(err), "%s: %v", tc.name, err)

		created, err := svc.CreateBacklogItem(owner, req())
		require.NoError(t, err, tc.name)
		assert.Equal(t, tc.skip, created.Msg.Item.SkipPlanning)
		assert.Equal(t, tc.auto, created.Msg.Item.AutoApprovePlan)
	}

	_, err := svc.CreateBacklogItem(context.Background(), connect.NewRequest(
		&sessionv1.CreateBacklogItemRequest{Title: "plain", SkipTriage: true}))
	assert.NoError(t, err, "creation without the flags stays open")
}

func TestUpdateBacklogItem_should_RequireOwner_Only_When_PlanFlagTurnsOn(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	owner := middleware.ContextWithOwnerSession(context.Background())
	anon := context.Background()

	for _, tc := range planFlagCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			item, err := storage.CreateBacklogItem(t.Context(), backlogdto.BacklogItemData{
				Title: tc.name, Status: string(domain.BacklogStatusIdea),
			})
			require.NoError(t, err)
			update := func(ctx context.Context, title string, skip, auto bool) error {
				_, err := svc.UpdateBacklogItem(ctx, connect.NewRequest(&sessionv1.UpdateBacklogItemRequest{
					ItemId: item.ID, Title: title, SkipPlanning: skip, AutoApprovePlan: auto,
				}))
				return err
			}

			err = update(anon, "sneaky", tc.skip, tc.auto)
			assert.True(t, middleware.IsOwnerSignInRequired(err), "%v", err)
			unchanged, err := storage.GetBacklogItem(t.Context(), item.ID)
			require.NoError(t, err)
			assert.Equal(t, tc.name, unchanged.Title, "a refused update writes nothing")
			assert.False(t, unchanged.SkipPlanning || unchanged.AutoApprovePlan)

			require.NoError(t, update(owner, "", tc.skip, tc.auto))
			assert.NoError(t, update(anon, "renamed", tc.skip, tc.auto), "resubmitting a set flag is not a change")
			assert.NoError(t, update(anon, "", false, false), "turning a flag off stays open")
		})
	}
}

// The send-back flow records the rejection first, then moves the item with the returned timestamp.
func TestRejectPlan_should_AllowTransitionWithReturnedTimestamp(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	svc := NewBacklogService(storage, nil, nil, nil, nil, nil)
	ctx := middleware.ContextWithOwnerSession(context.Background())
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title: "send back", Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)
	dir := t.TempDir()
	_, err = storage.UpdateBacklogItem(ctx, item.ID, backlogdto.BacklogItemUpdate{PlanArtifactsPath: &dir}, nil)
	require.NoError(t, err)

	rejected, err := svc.RejectPlan(ctx, connect.NewRequest(&sessionv1.RejectPlanRequest{ItemId: item.ID, Reason: "redo"}))
	require.NoError(t, err)
	moved, err := svc.TransitionBacklogItemStatus(ctx, connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId: item.ID, TargetStatus: string(domain.BacklogStatusReady), OverrideReason: "redo",
		ExpectedStatus: string(domain.BacklogStatusReview), ExpectedUpdatedAt: rejected.Msg.Item.UpdatedAt,
	}))
	require.NoError(t, err)
	assert.Equal(t, "redo", moved.Msg.Item.PlanRejectionReason)
}
