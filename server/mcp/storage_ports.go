package mcp

import (
	"context"

	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/instance"
	"github.com/tstapler/stapler-squad/session/workspacepeers"
)

// GoalStore is the slice of *session.Storage the goal tools call.
// *session.Storage and a recording test fake are its two implementations.
type GoalStore interface {
	SetSessionGoal(ctx context.Context, sessionUUID, goal, status string, tasks []instance.TaskNode, setBy, workspaceKey string) (*instance.SessionGoalData, error)
	GetSessionGoal(ctx context.Context, sessionUUID string) (*instance.SessionGoalData, error)
	UpdateSessionTaskStatus(ctx context.Context, sessionUUID, taskID, newStatus string) (*instance.SessionGoalData, error)
}

var _ GoalStore = (*session.Storage)(nil)

// PeerLister is the workspace-peer query behind list_workspace_peers.
// *workspacepeers.Lister and a recording test fake are its two implementations.
type PeerLister interface {
	ListWorkspacePeers(ctx context.Context, workspaceKey, excludeSessionUUID string) ([]workspacepeers.WorkspacePeer, error)
}

var _ PeerLister = (*workspacepeers.Lister)(nil)

var _ mcpkit.GuidanceStore = (*session.Storage)(nil)
