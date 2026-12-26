package triage

import (
	"context"
	"fmt"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/epicplan"
	"github.com/tstapler/stapler-squad/session/headless"
)

// plannerToolNames are the MCP tools an epic planner is pre-approved to call.
const plannerToolNames = "mcp__stapler-squad__create_backlog_item,mcp__stapler-squad__list_backlog_items," +
	"mcp__stapler-squad__get_backlog_item,mcp__stapler-squad__add_backlog_item_dependency"

// plannerRun is the epic-specific part of one triage run; the zero MCP config and a no-op
// release stand for every other item.
type plannerRun struct {
	mcpConfig string
	release   func()
}

func (h *TriageHandlers) beginPlannerRun(ctx context.Context, item *backlogdto.BacklogItemData, sessionUUID string) (plannerRun, error) {
	if item.ItemType != epicplan.ItemTypeEpic {
		return plannerRun{release: func() {}}, nil
	}
	mcpConfig, release, err := h.beginEpicPlanner(ctx, item.ID, sessionUUID)
	if err != nil {
		return plannerRun{}, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("cannot start the epic planner: %w", err))
	}
	return plannerRun{mcpConfig: mcpConfig, release: release}, nil
}

// apply gives the planner call its authenticated stapler-squad MCP connection.
func (p plannerRun) apply(opts headless.CallOptions) headless.CallOptions {
	if p.mcpConfig != "" {
		opts.MCPConfig = p.mcpConfig
		opts.AllowedTools = plannerToolNames
	}
	return opts
}
