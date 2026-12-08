package backlogtools

import (
	"context"
	"testing"
	"time"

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

// linkedCtx returns the context of a verified session linked (as role) to item.
func linkedCtx(t *testing.T, storage *session.Storage, itemID, role string) context.Context {
	t.Helper()
	ctx, _ := linkedSession(t, storage, itemID, role)
	return ctx
}

func linkedSession(t *testing.T, storage *session.Storage, itemID, role string) (context.Context, string) {
	t.Helper()
	caller := uuid.New().String()
	is, err := storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: caller, SessionRole: role})
	require.NoError(t, err)
	return mcpkit.WithVerifiedSessionUUID(mcpkit.WithSessionUUID(context.Background(), caller), caller), is.ID
}

func newItem(t *testing.T, storage *session.Storage, data backlogdto.BacklogItemData) *backlogdto.BacklogItemData {
	t.Helper()
	item, err := storage.CreateBacklogItem(context.Background(), data)
	require.NoError(t, err)
	return item
}

func itemCount(t *testing.T, storage *session.Storage) int {
	t.Helper()
	list, err := storage.ListBacklogItems(context.Background(), backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	return len(list)
}

func TestMCPCreateBacklogItem_should_PassChildToService_When_CallerIsTheEpicPlanner(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	ctx := linkedCtx(t, storage, epic.ID, instance.SessionRoleTriage)

	res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{
		"title": "child", "parent_id": epic.ID, "item_subtype": "contract", "file_boundaries": []any{"api/types"},
	}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "Created backlog item")
	require.Len(t, rpc.epicChildren, 1)
	assert.Equal(t, epic.ID, rpc.epicChildren[0].ParentID)
	assert.Equal(t, "contract", rpc.epicChildren[0].ItemSubtype)
	assert.Equal(t, []string{"api/types"}, rpc.epicChildren[0].FileBoundaries)
}

func TestMCPCreateBacklogItem_should_RefuseEpicChild_When_CallerIsNotTheOpenVerifiedPlanner(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	other := newItem(t, storage, backlogdto.BacklogItemData{Title: "unrelated"})

	claimed := uuid.New().String()
	_, err := storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: epic.ID, SessionUUID: claimed, SessionRole: instance.SessionRoleTriage})
	require.NoError(t, err)
	endedCtx, endedID := linkedSession(t, storage, epic.ID, instance.SessionRoleTriage)
	require.NoError(t, storage.UpdateItemSessionEnded(context.Background(), endedID, time.Now()))

	for name, ctx := range map[string]context.Context{
		"no identity":                    context.Background(),
		"claimed but unverified planner": mcpkit.WithSessionUUID(context.Background(), claimed),
		"finished planner":               endedCtx,
		"work session on the epic":       linkedCtx(t, storage, epic.ID, instance.SessionRoleWork),
		"planner of another item":        linkedCtx(t, storage, other.ID, instance.SessionRoleTriage),
	} {
		res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{"title": "injected", "parent_id": epic.ID, "item_subtype": "slice"}))
		require.NoError(t, err, name)
		assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, name)

		fin, err := h.createEpicIntegrationChild(ctx, mcptest.MakeToolReq(map[string]any{"epic_item_id": epic.ID, "sibling_item_ids": []any{other.ID}}))
		require.NoError(t, err, name)
		assert.Contains(t, mcptest.ToolText(t, fin), mcpkit.ErrPermissionDenied, name)
	}
	assert.Empty(t, rpc.epicChildren)
	assert.Empty(t, rpc.epicChildReqs)
}

func TestMCPCreateBacklogItem_should_RefuseCreatingAnEpic(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	res, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{"title": "big", "item_type": "epic", "skip_triage": true}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied)
	assert.Zero(t, itemCount(t, storage))
}

func TestMCPCreateBacklogItem_should_RecordProposal_When_ChildWorkerDiscoversWork(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	child := newItem(t, storage, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID})
	ctx := linkedCtx(t, storage, child.ID, instance.SessionRoleWork)

	res, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{"title": "found", "discovered_from_item_id": child.ID}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "Created backlog item")
	require.Len(t, rpc.proposed, 1)

	withParent, err := h.createBacklogItem(ctx, mcptest.MakeToolReq(map[string]any{"title": "sneaky", "parent_id": epic.ID, "discovered_from_item_id": child.ID}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, withParent), mcpkit.ErrPermissionDenied, "a child's worker cannot add to the epic")

	stranger, err := h.createBacklogItem(context.Background(), mcptest.MakeToolReq(map[string]any{"title": "x", "discovered_from_item_id": child.ID}))
	require.NoError(t, err)
	assert.Contains(t, mcptest.ToolText(t, stranger), mcpkit.ErrPermissionDenied)
	assert.Len(t, rpc.proposed, 1)
	assert.Empty(t, rpc.epicChildren)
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
	assert.Empty(t, rpc.epicChildren)
	assert.Empty(t, rpc.proposed)
}

func TestRouteEpicChildQuestion_should_NotifyEpicOnlyForEpicChildren(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	rpc := &recordingBacklogRPC{}
	h.backlogSvc = rpc
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	child := newItem(t, storage, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID})
	plain := newItem(t, storage, backlogdto.BacklogItemData{Title: "plain"})

	for _, tc := range []struct {
		item *backlogdto.BacklogItemData
		want int
	}{{plain, 0}, {child, 1}} {
		id := uuid.MustParse(tc.item.ID)
		h.routeEpicChildQuestion(context.Background(), &domain.GuidanceRequestData{ID: "q", ItemID: &id})
		assert.Len(t, rpc.ambiguous, tc.want, tc.item.Title)
	}
	h.routeEpicChildQuestion(context.Background(), &domain.GuidanceRequestData{})
	assert.Len(t, rpc.ambiguous, 1)
}

func TestMCPReportDuplicate_should_RefuseEpicsAndTheirChildren(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	target := newItem(t, storage, backlogdto.BacklogItemData{Title: "already done"})
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	child := newItem(t, storage, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID})
	check, _, err := storage.Repo.CreateIntegrationChild(context.Background(), epic.ID, []string{child.ID}, "make e2e")
	require.NoError(t, err)

	for _, item := range []*backlogdto.BacklogItemData{epic, child, check} {
		ctx := linkedCtx(t, storage, item.ID, instance.SessionRoleWork)
		res, err := h.reportDuplicate(ctx, mcptest.MakeToolReq(map[string]any{
			"item_id": item.ID, "duplicate_ref": "backlog:" + target.ID, "reason": "same",
		}))
		require.NoError(t, err, item.Title)
		assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, item.Title)
		stored, err := storage.GetBacklogItem(context.Background(), item.ID)
		require.NoError(t, err)
		assert.NotEqual(t, string(domain.BacklogStatusArchived), stored.Status, item.Title)
	}
}

// startProbe records the item's status when the epic spawn lock is released.
type startProbe struct {
	recordingBacklogRPC
	storage    *session.Storage
	releasedAt []string
}

func (p *startProbe) LockEpicChildStart(ctx context.Context, item *backlogdto.BacklogItemData) (func(), error) {
	return func() {
		if stored, err := p.storage.GetBacklogItem(ctx, item.ID); err == nil {
			p.releasedAt = append(p.releasedAt, stored.Status)
		}
	}, nil
}

func TestMCPResumeWork_should_HoldTheEpicSpawnLock_Until_TheStatusIsWritten(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	probe := &startProbe{storage: storage}
	h.backlogSvc = probe
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	child := newItem(t, storage, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID, Status: string(domain.BacklogStatusReady)})
	ctx := linkedCtx(t, storage, child.ID, instance.SessionRoleWork)

	res, err := h.resumeWork(ctx, mcptest.MakeToolReq(map[string]any{"item_id": child.ID}))
	require.NoError(t, err)
	require.Contains(t, mcptest.ToolText(t, res), "resumed")
	assert.Equal(t, []string{string(domain.BacklogStatusInProgress)}, probe.releasedAt)
}

func TestMCPRemoveDependency_should_RefuseAgentsUnblockingEpicWork(t *testing.T) {
	t.Parallel()
	h, storage := newDepHandlers(t)
	h.backlogSvc = &recordingBacklogRPC{}
	epic := newItem(t, storage, backlogdto.BacklogItemData{Title: "epic", ItemType: "epic"})
	blocker := newItem(t, storage, backlogdto.BacklogItemData{Title: "blocker"})
	child := newItem(t, storage, backlogdto.BacklogItemData{Title: "child", ParentID: epic.ID})
	check, _, err := storage.Repo.CreateIntegrationChild(context.Background(), epic.ID, []string{child.ID}, "make e2e")
	require.NoError(t, err)

	planner := linkedCtx(t, storage, epic.ID, instance.SessionRoleTriage)
	for name, tc := range map[string]struct {
		ctx     context.Context
		blocked string
	}{
		"integration check, planner":   {planner, check.ID},
		"integration check, anonymous": {context.Background(), check.ID},
		"epic child, its own worker":   {linkedCtx(t, storage, child.ID, instance.SessionRoleWork), child.ID},
	} {
		res, err := h.removeBacklogItemDependency(tc.ctx, mcptest.MakeToolReq(map[string]any{"blocker_item_id": blocker.ID, "blocked_item_id": tc.blocked}))
		require.NoError(t, err, name)
		assert.Contains(t, mcptest.ToolText(t, res), mcpkit.ErrPermissionDenied, name)
	}
}
