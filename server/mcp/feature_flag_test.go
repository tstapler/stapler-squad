package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/backlogtools"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
)

// disabled is a func() bool that always reports the feature as off.
func disabled() bool { return false }

// TestGoalHandlers_FeatureDisabled verifies every session-goal MCP tool
// rejects calls with FEATURE_DISABLED when enabledCheck reports false.
func TestGoalHandlers_FeatureDisabled(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	h := &goalHandlers{storage: storage, enabledCheck: disabled}
	ctx := mcpkit.WithSessionUUID(context.Background(), uuid.New().String())

	req := mcptest.MakeToolReq(map[string]interface{}{})

	t.Run("set_session_goal", func(t *testing.T) {
		result, err := h.setSessionGoal(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("get_session_goal", func(t *testing.T) {
		result, err := h.getSessionGoal(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("update_session_task", func(t *testing.T) {
		result, err := h.updateSessionTask(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})
}

// TestNewCore_GatesBacklogAndGoalToolRegistration verifies backlog/goal tools
// are not registered (and so absent from tools/list) when the flag is off at
// MCPServer construction time, and are registered when it's on.
func TestNewCore_GatesBacklogAndGoalToolRegistration(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	store := &mcptest.StubStore{}
	sbMgr := makeScrollbackMgr(t)

	backlogToolNames := []string{
		"get_backlog_item", "report_progress", "request_review",
		"submit_review_verdict", "submit_triage_result",
		"set_session_goal", "get_session_goal", "update_session_task",
	}

	t.Run("disabled at boot", func(t *testing.T) {
		s := NewCore(store, nil, sbMgr, storage, nil, func() bool { return false }, nil, nil, nil)
		tools := s.ListTools()
		for _, name := range backlogToolNames {
			_, present := tools[name]
			require.Falsef(t, present, "tool %q should not be registered when flag is off at boot", name)
		}
	})

	t.Run("enabled at boot", func(t *testing.T) {
		s := NewCore(store, nil, sbMgr, storage, nil, func() bool { return true }, nil, nil, nil)
		tools := s.ListTools()
		for _, name := range backlogToolNames {
			_, present := tools[name]
			require.Truef(t, present, "tool %q should be registered when flag is on at boot", name)
		}
	})

	t.Run("nil check defaults to enabled", func(t *testing.T) {
		s := NewCore(store, nil, sbMgr, storage, nil, nil, nil, nil, nil)
		tools := s.ListTools()
		_, present := tools["get_backlog_item"]
		require.True(t, present, "nil backlogEnabled must default to always-enabled for callers that don't wire the flag")
	})
}

// TestNewCore_should_WireNilTolerantAttacher_When_BacklogSvcIsLiteralNil verifies that
// passing a nil BacklogRPC through NewCore leaves
// backlogHandlers.backlogSvc nil (not a panic-prone half-wired state) — link_session_to_item
// must degrade to UNAVAILABLE, matching the stdio fallback path's own behavior (main.go).
func TestNewCore_should_WireNilTolerantAttacher_When_BacklogSvcIsLiteralNil(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	store := &mcptest.StubStore{}
	sbMgr := makeScrollbackMgr(t)

	var backlogSvc backlogtools.BacklogRPC // nil interface, as the stdio fallback (mcp_stdio.go) passes
	s := NewCore(store, nil, sbMgr, storage, nil, nil, nil, backlogSvc, nil)

	tool := s.GetTool("link_session_to_item")
	require.NotNil(t, tool, "link_session_to_item must still be registered even with a nil backlogSvc")

	ctx := mcpkit.WithSessionUUID(context.Background(), uuid.New().String())
	result, err := tool.Handler(ctx, mcptest.MakeToolReq(map[string]interface{}{"item_id": uuid.New().String()}))
	require.NoError(t, err, "must return an UNAVAILABLE result, not panic on a nil-wrapped interface")

	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool))
	require.Equal(t, mcpkit.ErrUnavailable, m["error"].(map[string]interface{})["code"])
}
