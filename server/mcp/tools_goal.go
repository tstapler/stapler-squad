package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	mcpserver "github.com/mark3labs/mcp-go/server"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/workspacepeers"
)

// goalHandlers implements session goal MCP tools.
type goalHandlers struct {
	storage      GoalStore
	peers        PeerLister
	store        session.InstanceStore
	eventBus     *events.EventBus
	enabledCheck func() bool // optional; nil means always-enabled (tests)
}

// registerGoalTools registers the goal-related MCP tools.
func registerGoalTools(s *mcpserver.MCPServer, h *goalHandlers) {
	s.AddTool(
		mcpgo.NewTool("set_session_goal",
			mcpgo.WithDescription("Set or update the goal and task tree for a session. If session_id is omitted, the calling session's UUID is used (agent self-reporting). Supports an optional structured task list for tracking sub-tasks. Goal status must be one of: idle, working, blocked, done."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the target session. Optional — defaults to the calling session if unset."),
			),
			mcpgo.WithString("goal",
				mcpgo.Description("Human-readable goal description (max 2000 chars)"),
				mcpgo.Required(),
			),
			mcpgo.WithString("status",
				mcpgo.Description("Goal status: idle, working, blocked, done (default: idle)"),
				mcpgo.DefaultString("idle"),
				mcpgo.Enum("idle", "working", "blocked", "done"),
			),
			mcpgo.WithArray("tasks",
				mcpgo.Description("Optional task tree (max 50 tasks, max depth 3). Each task: {id, title, status, children?}"),
			),
		),
		h.setSessionGoal,
	)

	s.AddTool(
		mcpgo.NewTool("get_session_goal",
			mcpgo.WithDescription("Retrieve the current goal and task state for a session."),
			mcpgo.WithString("session_id",
				mcpgo.Description("Session ID (title) of the session"),
				mcpgo.Required(),
			),
		),
		h.getSessionGoal,
	)

	s.AddTool(
		mcpgo.NewTool("update_session_task",
			mcpgo.WithDescription("Update the status of a specific task in the calling session's goal. Must be called from within the session (uses STAPLER_SESSION_UUID). Status must be one of: pending, in_progress, done, blocked."),
			mcpgo.WithString("task_id",
				mcpgo.Description("ID of the task to update"),
				mcpgo.Required(),
			),
			mcpgo.WithString("status",
				mcpgo.Description("New task status: pending, in_progress, done, blocked"),
				mcpgo.Required(),
				mcpgo.Enum("pending", "in_progress", "done", "blocked"),
			),
		),
		h.updateSessionTask,
	)

	s.AddTool(
		mcpgo.NewTool("list_workspace_peers",
			mcpgo.WithDescription("List other active sessions sharing this session's workspace (same GitHub repo, or same repo root for non-GitHub repos), across worktrees and branches. Excludes the calling session. Must be called from within a Stapler Squad session."),
		),
		h.listWorkspacePeers,
	)
}

// --- set_session_goal ---

type SetSessionGoalResult struct {
	mcpkit.MCPResult
	SessionUUID string `json:"session_uuid"`
	Goal        string `json:"goal"`
	Status      string `json:"status"`
	TasksTotal  int    `json:"tasks_total"`
}

func (h *goalHandlers) setSessionGoal(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	args := req.GetArguments()

	// Priority: (1) session_id param if provided, (2) callerSessionUUID from context.
	var targetUUID string
	var resolvedInst *instance.Instance
	if sessionID, ok := args["session_id"].(string); ok && sessionID != "" {
		inst, errR := h.findInstanceByID(sessionID)
		if errR != nil {
			return errR, nil
		}
		targetUUID = inst.UUID
		resolvedInst = inst
	} else {
		callerUUID, err := mcpkit.CallerSessionUUID(ctx)
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "session_id is required or call from within a Stapler Squad session", "Provide session_id or set STAPLER_SESSION_UUID."), nil
		}
		targetUUID = callerUUID
	}

	goal, ok := args["goal"].(string)
	if !ok || goal == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "goal is required", ""), nil
	}
	if len(goal) > 2000 {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "goal exceeds maximum length of 2000 characters", ""), nil
	}

	status := "idle"
	if s, ok := args["status"].(string); ok && s != "" {
		status = s
	}
	if !isValidGoalStatus(status) {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid goal status %q: must be one of idle, working, blocked, done", status), ""), nil
	}

	// Parse tasks array if provided.
	var tasks []sessiongoal.TaskNode
	if tasksRaw, ok := args["tasks"]; ok && tasksRaw != nil {
		b, err := json.Marshal(tasksRaw)
		if err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("failed to parse tasks: %v", err), ""), nil
		}
		if err := json.Unmarshal(b, &tasks); err != nil {
			return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid tasks format: %v", err), ""), nil
		}
	}

	if err := sessiongoal.ValidateTaskDepth(tasks, 1); err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, err.Error(), ""), nil
	}

	setBy := targetUUID // record who set it

	// Resolve the instance up front (if not already resolved via session_id) so
	// workspace_key can be stamped in the same upsert as the goal write, instead of a
	// separate follow-up UPDATE that could diverge from it on a crash between writes.
	// Prefer the already-resolved instance to avoid a second LoadInstances call.
	if resolvedInst == nil {
		resolvedInst, _ = h.findInstanceByUUID(targetUUID)
	}
	var workspaceKey string
	if resolvedInst != nil {
		workspaceKey = resolvedInst.WorkspaceKey()
	}

	goalData, err := h.storage.SetSessionGoal(ctx, targetUUID, goal, status, tasks, setBy, workspaceKey)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("failed to set goal: %v", err), ""), nil
	}

	// Update in-memory cache if the instance is loaded.
	if resolvedInst != nil {
		resolvedInst.Goal().SetCached(goalData)
		if h.eventBus != nil {
			h.eventBus.Publish(events.NewSessionUpdatedEvent(resolvedInst, []string{"goal"}))
		}
	}

	return mcpkit.OkResult(SetSessionGoalResult{
		MCPResult:   mcpkit.MCPResult{Success: true},
		SessionUUID: targetUUID,
		Goal:        goalData.Goal,
		Status:      goalData.Status,
		TasksTotal:  goalData.TasksTotal(),
	}), nil
}

// --- get_session_goal ---

func (h *goalHandlers) getSessionGoal(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	args := req.GetArguments()
	sessionID, ok := args["session_id"].(string)
	if !ok || sessionID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "session_id is required", ""), nil
	}

	inst, errR := h.findInstanceByID(sessionID)
	if errR != nil {
		return errR, nil
	}

	goalData, err := h.storage.GetSessionGoal(ctx, inst.UUID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, fmt.Sprintf("no goal set for session %q", sessionID), "Use set_session_goal to create one."), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("failed to get goal: %v", err), ""), nil
	}

	b, _ := json.Marshal(goalData)
	return mcpgo.NewToolResultText(string(b)), nil
}

// --- update_session_task ---

type UpdateSessionTaskResult struct {
	mcpkit.MCPResult
	TaskID     string `json:"task_id"`
	NewStatus  string `json:"new_status"`
	TasksDone  int    `json:"tasks_done"`
	TasksTotal int    `json:"tasks_total"`
}

func (h *goalHandlers) updateSessionTask(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	// Strictly requires callerSessionUUID — agent self-reporting only.
	callerUUID, err := mcpkit.CallerSessionUUID(ctx)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, err.Error(), "This tool can only be called from within a Stapler Squad session."), nil
	}

	args := req.GetArguments()
	taskID, ok := args["task_id"].(string)
	if !ok || taskID == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "task_id is required", ""), nil
	}

	newStatus, ok := args["status"].(string)
	if !ok || newStatus == "" {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, "status is required", ""), nil
	}
	if !sessiongoal.IsValidTaskStatus(newStatus) {
		return mcpkit.ErrResult(mcpkit.ErrInvalidArgument, fmt.Sprintf("invalid status %q: must be one of pending, in_progress, done, blocked", newStatus), ""), nil
	}

	// Verify the existing goal belongs to the caller session.
	existingGoal, err := h.storage.GetSessionGoal(ctx, callerUUID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, "no goal set for this session", "Use set_session_goal first."), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("failed to retrieve goal: %v", err), ""), nil
	}
	if existingGoal.SessionUUID != callerUUID {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, "goal session UUID mismatch", ""), nil
	}

	updatedGoal, err := h.storage.UpdateSessionTaskStatus(ctx, callerUUID, taskID, newStatus)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, "no goal set for this session", ""), nil
		}
		if strings.Contains(err.Error(), "not found") {
			return mcpkit.ErrResult(mcpkit.ErrItemNotFound, fmt.Sprintf("task %q not found in goal tree", taskID), "Use get_session_goal to list task IDs."), nil
		}
		return mcpkit.ErrResult(mcpkit.ErrInternalError, "failed to update task status", err.Error()), nil
	}

	// Update in-memory cache.
	inst, _ := h.findInstanceByUUID(callerUUID)
	if inst != nil {
		inst.Goal().SetCached(updatedGoal)
		if h.eventBus != nil {
			h.eventBus.Publish(events.NewSessionUpdatedEvent(inst, []string{"goal"}))
		}
	}

	return mcpkit.OkResult(UpdateSessionTaskResult{
		MCPResult:  mcpkit.MCPResult{Success: true},
		TaskID:     taskID,
		NewStatus:  newStatus,
		TasksDone:  updatedGoal.TasksDone(),
		TasksTotal: updatedGoal.TasksTotal(),
	}), nil
}

// --- list_workspace_peers ---

// WorkspacePeerResult is the wire representation of a workspacepeers.WorkspacePeer for MCP callers.
type WorkspacePeerResult struct {
	SessionUUID   string `json:"session_uuid"`
	Title         string `json:"title"`
	Branch        string `json:"branch"`
	Path          string `json:"path"`
	Status        string `json:"status"`
	Lifecycle     string `json:"lifecycle"` // active | stuck | gone
	InstanceLive  bool   `json:"instance_live"`
	GoalText      string `json:"goal_text,omitempty"`
	GoalStatus    string `json:"goal_status,omitempty"`
	GoalUpdatedAt string `json:"goal_updated_at,omitempty"`
}

type ListWorkspacePeersResult struct {
	mcpkit.MCPResult
	WorkspaceKey string                `json:"workspace_key"`
	Peers        []WorkspacePeerResult `json:"peers"`
}

func (h *goalHandlers) listWorkspacePeers(ctx context.Context, _ mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	if r := mcpkit.FeatureDisabledResult(h.enabledCheck); r != nil {
		return r, nil
	}
	callerUUID, err := mcpkit.CallerSessionUUID(ctx)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrPermissionDenied, err.Error(), "This tool can only be called from within a Stapler Squad session."), nil
	}
	if h.peers == nil {
		return mcpkit.ErrResult(mcpkit.ErrUnavailable, "workspace peer lookup is not wired in this process", ""), nil
	}

	data, err := h.store.ListInstanceData()
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, "failed to list sessions", ""), nil
	}
	var workspaceKey string
	for _, d := range data {
		if d.UUID == callerUUID {
			workspaceKey = d.WorkspaceKey()
			break
		}
	}
	if workspaceKey == "" {
		return mcpkit.OkResult(ListWorkspacePeersResult{MCPResult: mcpkit.MCPResult{Success: true}, Peers: []WorkspacePeerResult{}}), nil
	}

	peers, err := h.peers.ListWorkspacePeers(ctx, workspaceKey, callerUUID)
	if err != nil {
		return mcpkit.ErrResult(mcpkit.ErrInternalError, fmt.Sprintf("failed to list workspace peers: %v", err), ""), nil
	}
	workspacepeers.ApplyTmuxLiveness(peers, workspacepeers.LiveTmuxSessionUUIDs(ctx))

	out := make([]WorkspacePeerResult, 0, len(peers))
	for _, p := range peers {
		r := WorkspacePeerResult{
			SessionUUID:  p.SessionUUID,
			Title:        p.Title,
			Branch:       p.Branch,
			Path:         p.Path,
			Status:       p.Status.String(),
			Lifecycle:    p.Lifecycle(),
			InstanceLive: p.InstanceLive,
		}
		if p.Goal != nil {
			r.GoalText = p.Goal.Goal
			r.GoalStatus = p.Goal.Status
			r.GoalUpdatedAt = p.Goal.UpdatedAt.Format(time.RFC3339)
		}
		out = append(out, r)
	}

	return mcpkit.OkResult(ListWorkspacePeersResult{
		MCPResult:    mcpkit.MCPResult{Success: true},
		WorkspaceKey: workspaceKey,
		Peers:        out,
	}), nil
}

// --- helpers ---

// findInstanceByID finds an instance by session title/ID from the store.
func (h *goalHandlers) findInstanceByID(sessionID string) (*instance.Instance, *mcpgo.CallToolResult) {
	return mcpkit.FindInstanceByIDInStore(h.store, sessionID)
}

// findInstanceByUUID finds an instance by its UUID (used for cache updates).
// Returns nil, nil if not found (non-fatal).
func (h *goalHandlers) findInstanceByUUID(uuid string) (*instance.Instance, *mcpgo.CallToolResult) {
	return mcpkit.FindInstanceByUUIDInStore(h.store, uuid)
}

// isValidGoalStatus returns true if s is a recognized goal status value.
func isValidGoalStatus(s string) bool {
	switch s {
	case sessiongoal.GoalStatusIdle, sessiongoal.GoalStatusWorking, sessiongoal.GoalStatusBlocked, sessiongoal.GoalStatusDone:
		return true
	}
	return false
}
