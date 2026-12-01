package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestMCPCreateBacklogItem_should_PassEpicArgsToNormalizeAndStoreResult(t *testing.T) {
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	ctx := context.Background()
	parent, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "epic"})
	require.NoError(t, err)

	res, err := h.createBacklogItem(ctx, makeToolReq(map[string]any{
		"title":           "child",
		"parent_id":       parent.ID,
		"item_subtype":    "contract",
		"file_boundaries": []any{"api/types", "api/types"},
		"skip_triage":     false,
	}))
	require.NoError(t, err)
	require.Contains(t, toolText(t, res), "Created backlog item")

	require.Len(t, rpc.normalized, 1, "an epic child must be normalized by the service before it is stored")
	got := rpc.normalized[0]
	assert.Equal(t, parent.ID, got.ParentID)
	assert.Equal(t, "contract", got.ItemSubtype)
	assert.Equal(t, []string{"api/types", "api/types"}, got.FileBoundaries)
	require.Len(t, rpc.afterCreated, 1)
}

func TestMCPCreateBacklogItem_should_NormalizeEpicItemType(t *testing.T) {
	h, _ := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc

	res, err := h.createBacklogItem(context.Background(), makeToolReq(map[string]any{
		"title": "big", "item_type": "epic", "epic_concurrency_cap": float64(4), "epic_budget_tokens": float64(5000), "skip_triage": true,
	}))
	require.NoError(t, err)
	require.Contains(t, toolText(t, res), "Created backlog item")
	require.Len(t, rpc.normalized, 1)
	assert.Equal(t, "epic", rpc.normalized[0].ItemType)
	assert.Equal(t, 4, rpc.normalized[0].EpicConcurrencyCap)
	assert.Equal(t, int64(5000), rpc.normalized[0].EpicBudgetTokens)
}

func TestMCPCreateBacklogItem_should_RejectEpicArgs_When_ServiceRefuses(t *testing.T) {
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{normalizeErr: assert.AnError}
	h.backlogSvc = rpc
	ctx := context.Background()

	res, err := h.createBacklogItem(ctx, makeToolReq(map[string]any{
		"title": "child", "parent_id": missingItemUUID, "item_subtype": "slice", "skip_triage": true,
	}))
	require.NoError(t, err)
	assert.Contains(t, toolText(t, res), ErrInvalidArgument)
	list, err := storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	assert.Empty(t, list, "nothing may be stored when the epic rules reject the item")
}

func TestMCPCreateBacklogItem_should_RejectMalformedEpicIDs(t *testing.T) {
	h, _ := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	for _, key := range []string{"parent_id", "discovered_from_item_id"} {
		res, err := h.createBacklogItem(context.Background(), makeToolReq(map[string]any{"title": "x", key: "not-a-uuid", "skip_triage": true}))
		require.NoError(t, err)
		assert.Contains(t, toolText(t, res), ErrInvalidArgument, key)
	}
}

func TestMCPCreateBacklogItem_should_NotTouchEpicRules_ForPlainItem(t *testing.T) {
	h, _ := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	res, err := h.createBacklogItem(context.Background(), makeToolReq(map[string]any{"title": "plain", "skip_triage": true}))
	require.NoError(t, err)
	require.Contains(t, toolText(t, res), "Created backlog item")
	assert.Empty(t, rpc.normalized)
	assert.Empty(t, rpc.afterCreated)
}

func TestRouteEpicChildQuestion_should_NotifyEpicOnlyForEpicChildren(t *testing.T) {
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	ctx := context.Background()
	epic, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	require.NoError(t, err)
	child, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID})
	require.NoError(t, err)
	plain, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "plain"})
	require.NoError(t, err)

	for _, tc := range []struct {
		item *backlogdto.BacklogItemData
		want int
	}{{plain, 0}, {child, 1}} {
		id := uuid.MustParse(tc.item.ID)
		h.routeEpicChildQuestion(ctx, &domain.GuidanceRequestData{ItemID: &id}, "what is done?")
		assert.Len(t, rpc.ambiguous, tc.want, tc.item.Title)
	}
	h.routeEpicChildQuestion(ctx, &domain.GuidanceRequestData{}, "no item")
	assert.Len(t, rpc.ambiguous, 1)
}
