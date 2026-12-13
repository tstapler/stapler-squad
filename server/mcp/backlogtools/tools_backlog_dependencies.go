package backlogtools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

const errBacklogSvcNotWired = "backlog service not wired"

// connectErrResult maps a ConnectRPC handler error onto the MCP error codes so
// tools that delegate to BacklogService report the same failure classes the
// RPC does.
func connectErrResult(op string, err error) *mcpgo.CallToolResult {
	msg := fmt.Sprintf("%s: %v", op, err)
	switch connect.CodeOf(err) {
	case connect.CodeNotFound:
		return mcpkit.ErrResult(mcpkit.ErrItemNotFound, msg, itemNotFoundRemediation)
	case connect.CodeInvalidArgument:
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, msg, "")
	case connect.CodeFailedPrecondition:
		return mcpkit.ErrResult(mcpkit.ErrFailedPrecondition, msg, "")
	case connect.CodeAborted, connect.CodeAlreadyExists:
		return mcpkit.ErrResult(mcpkit.ErrConflict, msg, "")
	case connect.CodeUnavailable:
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, msg, "")
	default:
		return mcpkit.ErrResult(mcpkit.ErrInternalError, msg, "")
	}
}

// requireUUIDArg extracts a required UUID string argument.
func requireUUIDArg(args map[string]any, name string) (string, *mcpgo.CallToolResult) {
	v, ok := args[name].(string)
	if !ok || v == "" {
		return "", mcpkit.ErrResult(mcpkit.ErrInvalidArgument, name+" is required", "")
	}
	if err := mcpkit.ValidateUUID(v); err != nil {
		return "", mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("%s: %v", name, err), "Provide a valid UUID (e.g. from list_backlog_items).")
	}
	return v, nil
}

// --- add_backlog_item_dependency / remove_backlog_item_dependency ---

// dependencyOp describes one edge-mutating tool so add/remove share a handler.
type dependencyOp struct {
	tool string
	verb string
	// refuse, when set, denies the edge change before it is applied.
	refuse func(backlogdto.BacklogItemDependencyEdge) *mcpgo.CallToolResult
	apply  func(backlogdto.BacklogItemDependencyEdge) error
}

func (h *backlogHandlers) addBacklogItemDependency(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	return h.mutateDependency(ctx, req, dependencyOp{
		tool: "add_backlog_item_dependency",
		verb: "Added",
		apply: func(e backlogdto.BacklogItemDependencyEdge) error {
			_, err := h.backlogSvc.AddBacklogItemDependency(ctx, connect.NewRequest(&sessionv1.AddBacklogItemDependencyRequest{
				BlockerItemId: e.BlockerID,
				BlockedItemId: e.BlockedID,
			}))
			return err
		},
	})
}

func (h *backlogHandlers) removeBacklogItemDependency(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	return h.mutateDependency(ctx, req, dependencyOp{
		tool: "remove_backlog_item_dependency",
		verb: "Removed (or already absent)",
		refuse: func(e backlogdto.BacklogItemDependencyEdge) *mcpgo.CallToolResult {
			return h.refuseUnblocking(ctx, e.BlockedID)
		},
		apply: func(e backlogdto.BacklogItemDependencyEdge) error {
			_, err := h.backlogSvc.RemoveBacklogItemDependency(ctx, connect.NewRequest(&sessionv1.RemoveBacklogItemDependencyRequest{
				BlockerItemId: e.BlockerID,
				BlockedItemId: e.BlockedID,
			}))
			return err
		},
	})
}

func (h *backlogHandlers) mutateDependency(_ context.Context, req mcpgo.CallToolRequest, op dependencyOp) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	if h.backlogSvc == nil {
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, errBacklogSvcNotWired, ""), nil
	}
	args := req.GetArguments()
	blocker, bad := requireUUIDArg(args, "blocker_item_id")
	if bad != nil {
		return bad, nil
	}
	blocked, bad := requireUUIDArg(args, "blocked_item_id")
	if bad != nil {
		return bad, nil
	}
	edge := backlogdto.BacklogItemDependencyEdge{BlockerID: blocker, BlockedID: blocked}
	if op.refuse != nil {
		if errRes := op.refuse(edge); errRes != nil {
			return errRes, nil
		}
	}
	if err := op.apply(edge); err != nil {
		return connectErrResult(op.tool, err), nil
	}
	return mcpgo.NewToolResultText(fmt.Sprintf("%s dependency: %s is blocked by %s.", op.verb, blocked, blocker)), nil
}

// --- create_epic_integration_child ---

// createEpicIntegrationChild is the epic-planning-complete hook for agent planners: call it once
// every child of an epic exists. It creates the epic's integration child (blocked on every sibling).
func (h *backlogHandlers) createEpicIntegrationChild(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	if h.backlogSvc == nil {
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, errBacklogSvcNotWired, ""), nil
	}
	args := req.GetArguments()
	epicID, bad := requireUUIDArg(args, "epic_item_id")
	if bad != nil {
		return bad, nil
	}
	if errRes := h.requireEpicPlannerIfEpic(ctx, epicID); errRes != nil {
		return errRes, nil
	}
	raw, _ := args["sibling_item_ids"].([]any)
	siblings := make([]string, 0, len(raw))
	for _, v := range raw {
		id, ok := v.(string)
		if !ok || mcpkit.ValidateUUID(id) != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "sibling_item_ids must be UUID strings", ""), nil
		}
		siblings = append(siblings, id)
	}
	if len(siblings) == 0 {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "sibling_item_ids is required", ""), nil
	}
	resp, err := h.backlogSvc.CreateEpicIntegrationChild(ctx, connect.NewRequest(&sessionv1.CreateEpicIntegrationChildRequest{
		EpicItemId: epicID, SiblingItemIds: siblings,
	}))
	if err != nil {
		return connectErrResult("create_epic_integration_child", err), nil
	}
	return mcpgo.NewToolResultText(integrationChildResultText(resp.Msg.Item, epicID, len(siblings))), nil
}

func integrationChildResultText(child *sessionv1.BacklogItem, epicID string, siblings int) string {
	// The service only returns an archived child when it had passed; others are replaced.
	if st := child.Status; st == string(domain.BacklogStatusDone) || st == string(domain.BacklogStatusArchived) {
		return fmt.Sprintf("Integration child %s for epic %s has already passed; it no longer blocks the epic.", child.Id, epicID)
	}
	return fmt.Sprintf("Integration child %s is in place for epic %s, blocked on %d sibling(s). The epic cannot be marked done until it is done.",
		child.Id, epicID, siblings)
}

// --- trigger_triage ---

func (h *backlogHandlers) triggerTriage(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	if h.backlogSvc == nil {
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, errBacklogSvcNotWired, ""), nil
	}
	args := req.GetArguments()
	itemID, bad := requireUUIDArg(args, "item_id")
	if bad != nil {
		return bad, nil
	}
	// The platform re-plans an epic on its own triggers; asking for one is the owner's call.
	if errRes := h.refuseOnEpic(ctx, itemID, mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "agents cannot re-plan an epic", "The owner can run its triage in the web UI.")); errRes != nil {
		return errRes, nil
	}
	feedback, _ := args["feedback"].(string)
	if _, err := h.backlogSvc.TriggerTriage(ctx, connect.NewRequest(&sessionv1.TriggerTriageRequest{
		ItemId:   itemID,
		Feedback: feedback,
	})); err != nil {
		return connectErrResult("trigger_triage", err), nil
	}
	return mcpgo.NewToolResultText(fmt.Sprintf(
		"Triage started for %s. It runs asynchronously: use wait_for_backlog_event or get_backlog_item to observe the result.", itemID,
	)), nil
}

// --- transition_backlog_item_status ---

// transitionBacklogItemStatus deliberately omits the RPC's override_reason:
// an agent must not be able to bypass the status gates (review verdict,
// unresolved blockers) through this tool.
func (h *backlogHandlers) transitionBacklogItemStatus(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	if h.backlogSvc == nil {
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, errBacklogSvcNotWired, ""), nil
	}
	args := req.GetArguments()
	itemID, bad := requireUUIDArg(args, "item_id")
	if bad != nil {
		return bad, nil
	}
	target, _ := args["target_status"].(string)
	if target == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "target_status is required", ""), nil
	}
	expected, _ := args["expected_status"].(string)
	if expected == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "expected_status is required", "Pass the status you last observed via get_backlog_item; the transition is rejected if the item has moved since."), nil
	}
	resp, err := h.backlogSvc.TransitionBacklogItemStatus(domain.WithTransitionActor(ctx, instance.TriggeredByAgent), connect.NewRequest(&sessionv1.TransitionBacklogItemStatusRequest{
		ItemId:         itemID,
		TargetStatus:   target,
		ExpectedStatus: expected,
	}))
	if err != nil {
		return connectErrResult("transition_backlog_item_status", err), nil
	}
	return mcpgo.NewToolResultText(fmt.Sprintf("Transitioned %s: %s -> %s.", itemID, expected, resp.Msg.GetItem().GetStatus())), nil
}

// maxDependsOn bounds create_backlog_item's per-call dependency fan-out.
const maxDependsOn = 50

// parseDependsOn validates create_backlog_item's optional depends_on list and
// confirms each blocker exists, so a bad ID fails the call before any item is
// created rather than leaving a half-linked item behind.
func (h *backlogHandlers) parseDependsOn(ctx context.Context, args map[string]any) ([]string, *mcpgo.CallToolResult) {
	rawVal, present := args["depends_on"]
	if !present || rawVal == nil {
		return nil, nil
	}
	raw, ok := rawVal.([]any)
	if !ok {
		return nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "depends_on must be an array of backlog item UUIDs", "")
	}
	if len(raw) > maxDependsOn {
		return nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("depends_on has %d entries; the maximum is %d", len(raw), maxDependsOn), "")
	}
	seen := make(map[string]bool, len(raw))
	var ids []string
	for _, v := range raw {
		id, _ := v.(string)
		if err := mcpkit.ValidateUUID(id); err != nil {
			return nil, mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("depends_on: %v", err), "depends_on takes backlog item UUIDs.")
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		if _, err := h.storage.GetBacklogItem(ctx, id); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil, mcpkit.ErrResult(mcpkit.ErrItemNotFound, fmt.Sprintf("depends_on: backlog item %q not found", id), itemNotFoundRemediation)
			}
			return nil, mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("depends_on: look up %s: %v", id, err), "")
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func registerBacklogDependencyTools(s *mcpserver.MCPServer, h *backlogHandlers) {
	edgeTool := func(name, desc string) mcpgo.Tool {
		return mcpgo.NewTool(name,
			mcpgo.WithDescription(desc),
			mcpgo.WithString("blocker_item_id",
				mcpgo.Description("UUID of the prerequisite item that must reach done or archived first"),
				mcpgo.Required(),
			),
			mcpgo.WithString("blocked_item_id",
				mcpgo.Description("UUID of the dependent item that waits on the blocker"),
				mcpgo.Required(),
			),
		)
	}
	s.AddTool(edgeTool("add_backlog_item_dependency",
		"Make blocked_item_id wait on blocker_item_id: the dependent is never auto-started until the blocker is done, archived or deleted. "+
			"Rejects self-dependencies and cycles; adding an existing edge is a no-op. get_backlog_item shows the result under \"## Dependencies\"."),
		h.addBacklogItemDependency)
	s.AddTool(edgeTool("remove_backlog_item_dependency",
		"Remove a blocker->blocked dependency edge. Idempotent: removing an edge that does not exist succeeds."),
		h.removeBacklogItemDependency)

	s.AddTool(
		mcpgo.NewTool("create_epic_integration_child",
			mcpgo.WithDescription("Call once after planning an epic, when every child item exists: creates the epic's single integration child, blocked on every sibling, which runs the epic's end-to-end check (its \"e2e:\" acceptance criterion, else the pipeline mode's done command) and gates the epic's done transition. Idempotent. Fails with failed_precondition when the epic_integration_child_enabled flag is off or the epic defines no e2e command."),
			mcpgo.WithString("epic_item_id", mcpgo.Description("UUID of the epic item"), mcpgo.Required()),
			mcpgo.WithArray("sibling_item_ids",
				mcpgo.Description("UUIDs of every child of the epic (max 200)"),
				mcpgo.Items(map[string]any{"type": "string"}),
				mcpgo.Required(),
			),
		),
		h.createEpicIntegrationChild,
	)

	s.AddTool(
		mcpgo.NewTool("trigger_triage",
			mcpgo.WithDescription("Start (or refine) triage for a backlog item in idea or ready status. Asynchronous: returns once triage has started; use wait_for_backlog_event or get_backlog_item for the outcome. The item needs an absolute repo_path."),
			mcpgo.WithString("item_id", mcpgo.Description("UUID of the backlog item"), mcpgo.Required()),
			mcpgo.WithString("feedback", mcpgo.Description("Optional: refine the most recent completed triage result with this feedback instead of a fresh run")),
		),
		h.triggerTriage,
	)

	s.AddTool(
		mcpgo.NewTool("transition_backlog_item_status",
			mcpgo.WithDescription("Move a backlog item to target_status, guarded by expected_status (compare-and-swap: rejected if the item is no longer in that status). "+
				"Normal gates still apply — e.g. starting work is refused while a blocker is unresolved, and done needs a passing review verdict. There is no override."),
			mcpgo.WithString("item_id", mcpgo.Description("UUID of the backlog item"), mcpgo.Required()),
			mcpgo.WithString("target_status", mcpgo.Description("Status to move to, e.g. queued, in_progress"), mcpgo.Required()),
			mcpgo.WithString("expected_status", mcpgo.Description("The status you last observed; guards against concurrent changes"), mcpgo.Required()),
		),
		h.transitionBacklogItemStatus,
	)
}

// writeDependenciesSection renders blocked_by/blocking edges (id, title,
// status) so an agent can see why an item is blocked. Titles come from other
// items, so they are sanitized like any other agent-visible user text.
func (h *backlogHandlers) writeDependenciesSection(ctx context.Context, sb *strings.Builder, itemID string) {
	blockedBy, blocking, err := h.storage.ListBacklogItemDependencies(ctx, itemID)
	if err != nil || (len(blockedBy) == 0 && len(blocking) == 0) {
		return
	}
	sb.WriteString("## Dependencies\n")
	writeRefs := func(label string, refs []backlogdto.BacklogItemDependencyRef) {
		if len(refs) == 0 {
			return
		}
		fmt.Fprintf(sb, "%s:\n", label)
		for _, r := range refs {
			fmt.Fprintf(sb, "- %s \"%s\" (status: %s)\n", r.ItemID, pipeline.SanitizeForAgentContext(r.Title, 200), r.Status)
		}
	}
	writeRefs("blocked_by", blockedBy)
	writeRefs("blocking", blocking)
	sb.WriteString("\n")
}
