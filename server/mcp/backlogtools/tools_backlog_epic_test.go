package backlogtools

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// linkedCtx returns a context for a session linked (as role) to item.
func linkedCtx(t *testing.T, storage *session.Storage, itemID, role string) context.Context {
	t.Helper()
	caller := uuid.New().String()
	_, err := storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: caller, SessionRole: role})
	require.NoError(t, err)
	return mcpkit.WithSessionUUID(context.Background(), caller)
}

func TestMCPCreateBacklogItem_should_PassEpicArgsToNormalizeAndStoreResult(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	parent, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "epic"})
	require.NoError(t, err)
	ctx := linkedCtx(t, storage, parent.ID, instance.SessionRoleTriage)

	res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{
		"title":           "child",
		"parent_id":       parent.ID,
		"item_subtype":    "contract",
		"file_boundaries": []any{"api/types", "api/types"},
		"skip_triage":     false,
	}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "Created backlog item")

	require.Len(t, rpc.normalized, 1, "an epic child must be normalized by the service before it is stored")
	got := rpc.normalized[0]
	assert.Equal(t, parent.ID, got.ParentID)
	assert.Equal(t, "contract", got.ItemSubtype)
	assert.Equal(t, []string{"api/types", "api/types"}, got.FileBoundaries)
	require.Len(t, rpc.afterCreated, 1)
}

func TestMCPCreateBacklogItem_should_NormalizeEpicItemType(t *testing.T) {
	t.Parallel()
	h, _ := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc

	res, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{
		"title": "big", "item_type": "epic", "epic_concurrency_cap": float64(4), "epic_budget_tokens": float64(5000), "skip_triage": true,
	}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "Created backlog item")
	require.Len(t, rpc.normalized, 1)
	assert.Equal(t, "epic", rpc.normalized[0].ItemType)
	assert.Equal(t, 4, rpc.normalized[0].EpicConcurrencyCap)
	assert.Equal(t, int64(5000), rpc.normalized[0].EpicBudgetTokens)
}

func TestMCPCreateBacklogItem_should_RejectEpicArgs_When_ServiceRefuses(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{normalizeErr: assert.AnError}
	h.backlogSvc = rpc
	ctx := context.Background()

	res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{
		"title": "child", "parent_id": missingItemUUID, "item_subtype": "slice", "skip_triage": true,
	}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrInvalidArgument)
	list, err := storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	assert.Empty(t, list, "nothing may be stored when the epic rules reject the item")
}

func TestMCPCreateBacklogItem_should_RejectMalformedEpicIDs(t *testing.T) {
	t.Parallel()
	h, _ := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	for _, key := range []string{"parent_id", "discovered_from_item_id"} {
		res, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{"title": "x", key: "not-a-uuid", "skip_triage": true}))
		require.NoError(t, err)
		assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrInvalidArgument, key)
	}
}

func TestMCPCreateBacklogItem_should_NotTouchEpicRules_ForPlainItem(t *testing.T) {
	t.Parallel()
	h, _ := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	res, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{"title": "plain", "skip_triage": true}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "Created backlog item")
	assert.Empty(t, rpc.normalized)
	assert.Empty(t, rpc.afterCreated)
}

func TestRouteEpicChildQuestion_should_NotifyEpicOnlyForEpicChildren(t *testing.T) {
	t.Parallel()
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

func TestMCPCreateBacklogItem_should_RefuseAttachingToAnEpicTheCallerIsNotLinkedTo(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	victim, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "victim epic"})
	require.NoError(t, err)
	other, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "unrelated"})
	require.NoError(t, err)
	args := map[string]any{"title": "injected", "parent_id": victim.ID, "item_subtype": "slice", "skip_triage": true}

	for name, ctx := range map[string]context.Context{
		"session of another item": linkedCtx(t, storage, other.ID, instance.SessionRoleWork),
	} {
		res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(args))
		require.NoError(t, err, name)
		assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, name)
	}
	list, err := storage.ListBacklogItems(context.Background(), backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	assert.Len(t, list, 2, "no child may be created for an unauthorized caller")
}

func TestMCPCreateBacklogItem_should_AllowEpicChild_When_CallerHasNoSessionIdentity(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	epic, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "epic"})
	require.NoError(t, err)

	res, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{
		"title": "child", "parent_id": epic.ID, "item_subtype": "slice", "skip_triage": true,
	}))
	require.NoError(t, err)
	assert.NotContains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, "the headless planner has no session identity")
}

func TestMCPCreateBacklogItem_should_AllowEpicChild_When_CallerIsLinkedToEpicOrDiscoveredFromChild(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	epic, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "epic"})
	require.NoError(t, err)
	source, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "source child"})
	require.NoError(t, err)

	for name, tc := range map[string]struct {
		ctx  context.Context
		args map[string]any
	}{
		"planner linked to the epic": {
			linkedCtx(t, storage, epic.ID, instance.SessionRoleTriage),
			map[string]any{"title": "a", "parent_id": epic.ID, "item_subtype": "slice", "skip_triage": true},
		},
		"session linked to the discovered_from child": {
			linkedCtx(t, storage, source.ID, instance.SessionRoleWork),
			map[string]any{"title": "b", "parent_id": epic.ID, "discovered_from_item_id": source.ID, "item_subtype": "slice", "skip_triage": true},
		},
	} {
		res, err := h.createBacklogItem(tc.ctx, mcptest.MakeToolReq(tc.args))
		require.NoError(t, err, name)
		assert.NotContains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, name)
	}
}
