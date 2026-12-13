package mcp

import (
	"context"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/sessiongoal"
	"github.com/tstapler/stapler-squad/session/workspacepeers"
)

// GoalStore is the slice of *session.Storage the goal tools call.
// *session.Storage and a recording test fake are its two implementations.
type GoalStore interface {
	SetSessionGoal(ctx context.Context, sessionUUID, goal, status string, tasks []sessiongoal.TaskNode, setBy, workspaceKey string) (*sessiongoal.SessionGoalData, error)
	GetSessionGoal(ctx context.Context, sessionUUID string) (*sessiongoal.SessionGoalData, error)
	UpdateSessionTaskStatus(ctx context.Context, sessionUUID, taskID, newStatus string) (*sessiongoal.SessionGoalData, error)
}

var _ GoalStore = (*session.Storage)(nil)

// PeerLister is the workspace-peer query behind list_workspace_peers.
// *workspacepeers.Lister and a recording test fake are its two implementations.
type PeerLister interface {
	ListWorkspacePeers(ctx context.Context, workspaceKey, excludeSessionUUID string) ([]workspacepeers.WorkspacePeer, error)
}

var _ PeerLister = (*workspacepeers.Lister)(nil)
