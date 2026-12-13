package backlogtools

import (
	"context"
	"testing"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// TestBacklogHandlers_FeatureDisabled verifies every backlog MCP tool rejects
// calls with FEATURE_DISABLED when enabledCheck reports false, before any
// other validation runs.
func TestBacklogHandlers_FeatureDisabled(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, enabledCheck: func() bool { return false }}
	ctx := mcpkit.WithSessionUUID(context.Background(), uuid.New().String())

	req := mcptest.MakeToolReq(map[string]interface{}{})

	t.Run("get_backlog_item", func(t *testing.T) {
		result, err := h.getBacklogItem(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.False(t, m["success"].(bool))
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("list_backlog_items", func(t *testing.T) {
		result, err := h.listBacklogItems(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.False(t, m["success"].(bool))
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("report_progress", func(t *testing.T) {
		result, err := h.reportProgress(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("request_review", func(t *testing.T) {
		result, err := h.requestReview(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("submit_review_verdict", func(t *testing.T) {
		result, err := h.submitReviewVerdict(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})

	t.Run("submit_triage_result", func(t *testing.T) {
		result, err := h.submitTriageResult(ctx, req)
		require.NoError(t, err)
		m := mcptest.ParseResult(t, result)
		require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
	})
}

// TestBacklogHandlers_LiveToggleTakesEffectWithoutRestart verifies enabledCheck
// is re-read on every call (not cached at handler construction), so flipping
// the flag mid-session changes behavior on the very next call.
func TestBacklogHandlers_LiveToggleTakesEffectWithoutRestart(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)

	item, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{
		Title:    "Live toggle test item",
		Status:   string(domain.BacklogStatusIdea),
		Priority: 1,
	})
	require.NoError(t, err)

	enabled := true
	h := &backlogHandlers{storage: storage, enabledCheck: func() bool { return enabled }}
	req := mcptest.MakeToolReq(map[string]interface{}{"item_id": item.ID})

	// First call: flag on, succeeds — getBacklogItem returns human-readable
	// markdown on success, not the {"success":...} JSON envelope errResult uses.
	result, err := h.getBacklogItem(context.Background(), req)
	require.NoError(t, err)
	tc, ok := result.Content[0].(mcpgo.TextContent)
	require.True(t, ok)
	require.Contains(t, tc.Text, item.Title)

	// Flip the flag off; the very next call must reject without a restart.
	enabled = false
	result, err = h.getBacklogItem(context.Background(), req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool))
	require.Equal(t, mcpkit.ErrFeatureDisabled, m["error"].(map[string]interface{})["code"])
}
