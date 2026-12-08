package backlogtools

// Epic items over MCP: who may add to an epic, and what an agent may not do to one. Creating an
// epic and approving its plan are owner actions with no MCP tool.

import (
	"context"
	"errors"
	"fmt"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/instance"
)

const plannerOnlyRemediation = "Only the epic's own planner session may do this; the owner can do it in the web UI."

// holdsOpenRole reports whether the caller's verified session has an unfinished session of one of
// roles on itemID. A claimed but unverified identity never qualifies.
func (h *backlogHandlers) holdsOpenRole(ctx context.Context, itemID string, roles ...string) (bool, error) {
	caller, ok := mcpkit.VerifiedCallerSessionUUID(ctx)
	if !ok {
		return false, nil
	}
	sessions, err := h.storage.ListItemSessions(ctx, itemID)
	if err != nil {
		return false, fmt.Errorf("list item sessions: %w", err)
	}
	for _, s := range sessions {
		if s.SessionUUID != caller || s.EndedAt != nil {
			continue
		}
		for _, role := range roles {
			if s.Role == role {
				return true, nil
			}
		}
	}
	return false, nil
}

func (h *backlogHandlers) requireRole(ctx context.Context, itemID, refusal string, roles ...string) *mcpgo.CallToolResult {
	ok, err := h.holdsOpenRole(ctx, itemID, roles...)
	switch {
	case err != nil:
		return mcpkit.ErrResult(mcpkit.ErrInternalError, err.Error(), "Retry the call.")
	case !ok:
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, refusal, plannerOnlyRemediation)
	}
	return nil
}

func (h *backlogHandlers) requireEpicPlanner(ctx context.Context, epicID string) *mcpgo.CallToolResult {
	return h.requireRole(ctx, epicID, "only the planner session of this epic may add to it or finalize its plan", instance.SessionRoleTriage)
}

// readEpicCreateArgs reads the epic-decomposition arguments of create_backlog_item into data.
func readEpicCreateArgs(args map[string]any, data *backlogdto.BacklogItemData) *mcpgo.CallToolResult {
	if itemType, _ := args["item_type"].(string); itemType != "" {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "agents cannot create epics", "Ask the owner to create the epic in the web UI.")
	}
	data.ParentID, _ = args["parent_id"].(string)
	data.ItemSubtype, _ = args["item_subtype"].(string)
	data.DiscoveredFromItemID, _ = args["discovered_from_item_id"].(string)
	for _, id := range []string{data.ParentID, data.DiscoveredFromItemID} {
		if id != "" {
			if err := mcpkit.ValidateUUID(id); err != nil {
				return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), "")
			}
		}
	}
	if raw, ok := args["file_boundaries"].([]any); ok {
		for _, v := range raw {
			if s, ok := v.(string); ok {
				data.FileBoundaries = append(data.FileBoundaries, s)
			}
		}
	}
	return nil
}

// storeCreatedItem stores data on the path its epic arguments call for. outsideTriage is true for
// items triage must leave alone: epic children and work proposed by one.
func (h *backlogHandlers) storeCreatedItem(ctx context.Context, data backlogdto.BacklogItemData) (created *backlogdto.BacklogItemData, outsideTriage bool, errRes *mcpgo.CallToolResult) {
	var err error
	switch {
	case data.ParentID == "" && data.DiscoveredFromItemID == "" && data.ItemSubtype == "":
		created, err = h.storage.CreateBacklogItem(ctx, data)
		if err != nil {
			return nil, false, mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("create backlog item: %v", err), "")
		}
		return created, false, nil
	case h.backlogSvc == nil:
		return nil, false, mcpkit.ErrResult(mcpkit.ErrInternalError, "backlog service unavailable on this server configuration", "")
	case data.ParentID == "" && data.DiscoveredFromItemID != "":
		if errRes := h.requireRole(ctx, data.DiscoveredFromItemID, "only the session working an epic child may report work discovered from it", instance.SessionRoleWork); errRes != nil {
			return nil, false, errRes
		}
		created, err = h.backlogSvc.ProposeDiscoveredWork(ctx, data)
	default:
		if errRes := h.requireEpicPlanner(ctx, data.ParentID); errRes != nil {
			return nil, false, errRes
		}
		created, err = h.backlogSvc.CreateEpicChild(ctx, data)
	}
	if err != nil {
		return nil, false, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(),
			"An epic child needs a valid parent_id (an epic), item_subtype contract, tracer_bullet or slice, and acceptance criteria.")
	}
	return created, true, nil
}

// loadForEpicGuard loads the item a guard judges. Both results are nil for a missing item, which
// the guarded call reports itself.
func (h *backlogHandlers) loadForEpicGuard(ctx context.Context, itemID string) (*backlogdto.BacklogItemData, *mcpgo.CallToolResult) {
	item, err := h.storage.GetBacklogItem(ctx, itemID)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return nil, nil
	case err != nil:
		return nil, mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("load item %s: %v", itemID, err), "Retry the call.")
	}
	return item, nil
}

// requireEpicPlannerIfEpic guards finalizing a plan; a non-epic parent keeps the older behavior.
func (h *backlogHandlers) requireEpicPlannerIfEpic(ctx context.Context, itemID string) *mcpgo.CallToolResult {
	item, errRes := h.loadForEpicGuard(ctx, itemID)
	if item == nil || item.ItemType != epicplan.ItemTypeEpic {
		return errRes
	}
	return h.requireEpicPlanner(ctx, itemID)
}

// refuseOnEpic returns refusal when itemID is an epic.
func (h *backlogHandlers) refuseOnEpic(ctx context.Context, itemID string, refusal *mcpgo.CallToolResult) *mcpgo.CallToolResult {
	item, errRes := h.loadForEpicGuard(ctx, itemID)
	if item == nil || item.ItemType != epicplan.ItemTypeEpic {
		return errRes
	}
	return refusal
}

// lockEpicChildStart applies an epic child's holds before a tool starts it. On success the
// caller calls unlock once the status is written.
func (h *backlogHandlers) lockEpicChildStart(ctx context.Context, item *backlogdto.BacklogItemData) (unlock func(), errRes *mcpgo.CallToolResult) {
	if item.ParentID == "" {
		return func() {}, nil
	}
	if h.backlogSvc == nil {
		return nil, mcpkit.ErrResult(mcpkit.ErrUnavailable, errBacklogSvcNotWired, "")
	}
	unlock, err := h.backlogSvc.LockEpicChildStart(ctx, item)
	if err != nil {
		return nil, mcpkit.ErrResult(mcpkit.ErrFailedPrecondition, err.Error(), "Wait for the epic to allow it.")
	}
	return unlock, nil
}

// refuseDuplicateOfEpicWork stops an agent from archiving an epic or part of its plan as a
// duplicate: the epic could then close without that work.
func refuseDuplicateOfEpicWork(item *backlogdto.BacklogItemData) *mcpgo.CallToolResult {
	if item.ItemType != epicplan.ItemTypeEpic && item.ParentID == "" {
		return nil
	}
	return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "an agent cannot close an epic or an epic child as a duplicate",
		"Report it to the owner, who can archive it in the web UI.")
}

// refuseUnblocking stops an agent from removing an edge that orders an epic's work: any edge into
// an epic's integration check, and, for anyone but the planner, any edge into an epic child.
func (h *backlogHandlers) refuseUnblocking(ctx context.Context, blockedID string) *mcpgo.CallToolResult {
	item, errRes := h.loadForEpicGuard(ctx, blockedID)
	switch {
	case item == nil || item.ParentID == "":
		return errRes
	case item.IsIntegrationChild:
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "an agent cannot unblock an integration check", "The owner can remove the dependency in the web UI.")
	}
	return h.requireEpicPlanner(ctx, item.ParentID)
}
