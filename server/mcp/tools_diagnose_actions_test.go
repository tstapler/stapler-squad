package mcp

import (
	"context"
	"fmt"
	"strings"

	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/backlogstore"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestSubmitDiagnosisResult_should_PopulateItemSessionDiagnoseResult(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)
	fi, err := storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "filed", Status: string(domain.BacklogStatusIdea)})
	require.NoError(t, err)
	filed := fi.ID

	res, err := dh.submitDiagnosisResult(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "outcome": "BUG_FILED", "summary": "found it", "filed_item_id": filed,
	}))
	require.NoError(t, err)
	require.False(t, res.IsError)

	sessions, err := storage.ListItemSessions(context.Background(), itemID)
	require.NoError(t, err)
	require.Len(t, sessions, 1)
	dr, ok := backlogstore.ParseDiagnoseResult(sessions[0].DiagnoseResult)
	require.True(t, ok)
	assert.Equal(t, "BUG_FILED", dr.Outcome)
	assert.Equal(t, "found it", dr.Summary)
	assert.Equal(t, filed, dr.FiledItemID)
	assert.False(t, dr.DiagnosedAt.IsZero())
}

func TestSuggestWorkflowAction_should_PersistSuggestion_ThenDismiss(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "recommendation": "Move back to ready", "action_type": "transition_status",
	}))
	require.NoError(t, err)
	require.False(t, res.IsError)

	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	sugs := backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions)
	require.Len(t, sugs, 1)
	assert.Equal(t, "Move back to ready", sugs[0].Recommendation)
	assert.Equal(t, sessUUID, sugs[0].SessionUUID)
	assert.False(t, sugs[0].Dismissed)

	require.NoError(t, storage.DismissWorkflowSuggestion(context.Background(), itemID, sugs[0].SuggestionID))
	item, err = storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	assert.True(t, backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions)[0].Dismissed)

	err = storage.DismissWorkflowSuggestion(context.Background(), itemID, "missing")
	require.ErrorIs(t, err, domain.ErrNotFound)
}

func TestSuggestWorkflowAction_should_RejectUnknownTargetStatus(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "recommendation": "x", "action_type": "transition_status", "target_status": "invalid_slug",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, res)
	require.False(t, m["success"].(bool))
	assert.Contains(t, m["error"].(map[string]interface{})["message"], "target_status must be one of")

	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	assert.Empty(t, backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions), "the rejected call must not persist")
}

func TestSuggestWorkflowAction_should_RejectTargetStatus_When_ActionTypeIsNotTransition(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "recommendation": "x", "action_type": "operator_note", "target_status": "done",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, res)
	require.False(t, m["success"].(bool))
	assert.Contains(t, m["error"].(map[string]interface{})["message"], "target_status requires action_type=transition_status")

	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	assert.Empty(t, backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions))
}

func TestSuggestWorkflowAction_should_PersistTargetStatus_When_Valid(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	for _, args := range []map[string]interface{}{
		{"item_id": itemID, "recommendation": "Ship it", "action_type": "transition_status", "target_status": "done"},
		{"item_id": itemID, "recommendation": "plain note", "action_type": "operator_note"},
	} {
		res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(args))
		require.NoError(t, err)
		require.False(t, res.IsError)
	}

	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	sugs := backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions)
	require.Len(t, sugs, 2)
	assert.Equal(t, "done", sugs[0].TargetStatus)
	assert.Empty(t, sugs[1].TargetStatus)
}

func TestSuggestWorkflowAction_should_RejectNonDiagnoseCaller(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupReviewSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "recommendation": "x", "action_type": "operator_note",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, res)
	require.False(t, m["success"].(bool))
	assert.Equal(t, mcpkit.ErrPermissionDenied, m["error"].(map[string]interface{})["code"])

	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	assert.Empty(t, backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions))
}

func TestSuggestWorkflowAction_should_RejectInvalidActionType(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	res, err := dh.suggestWorkflowAction(mcpkit.WithSessionUUID(context.Background(), sessUUID), mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "recommendation": "x", "action_type": "delete_everything",
	}))
	require.NoError(t, err)
	assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ParseResult(t, res)["error"].(map[string]interface{})["code"])
}

func TestReportHarnessGap_should_CreateTaggedBlockedItem_ForAnyCaller(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupReviewSession(t, storage) // open to non-diagnose callers
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	res, err := dh.reportHarnessGap(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID, "title": "Harness drops nudges", "evidence": "log line X", "severity": "high",
	}))
	require.NoError(t, err)
	require.False(t, res.IsError)

	items, err := storage.ListBacklogItems(context.Background(), backlogdto.BacklogItemFilter{})
	require.NoError(t, err)
	var filed *backlogdto.BacklogItemData
	for i := range items {
		if items[i].Title == "Harness drops nudges" {
			filed = &items[i]
		}
	}
	require.NotNil(t, filed, "harness-gap item must exist")
	full, err := storage.GetBacklogItem(context.Background(), filed.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"harness:bug", "auto-diagnose"}, full.Labels)
	assert.Contains(t, full.Description, "log line X")
	assert.Contains(t, full.Description, sessUUID)
	assert.Contains(t, full.Description, itemID)
	assert.Contains(t, full.Description, "high")

	blockedBy, _, err := storage.ListBacklogItemDependencies(context.Background(), filed.ID)
	require.NoError(t, err)
	require.Len(t, blockedBy, 1)
	assert.Equal(t, itemID, blockedBy[0].ItemID)
}

func TestSuggestWorkflowAction_should_RejectBadArgsAndDuplicates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args map[string]interface{}
		want string
	}{
		{"missing recommendation", map[string]interface{}{"action_type": "operator_note"}, mcpkit.ErrInvalidArgument},
		{"too long", map[string]interface{}{"recommendation": strings.Repeat("a", maxWorkflowRecommendationLen+1), "action_type": "operator_note"}, mcpkit.ErrInvalidArgument},
		{"bad action", map[string]interface{}{"recommendation": "x", "action_type": "nope"}, mcpkit.ErrInvalidArgument},
		{"bad item id", map[string]interface{}{"item_id": "nope", "recommendation": "x", "action_type": "operator_note"}, mcpkit.ErrInvalidArgument},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage := mcptest.NewTestBacklogStorage(t)
			itemID, sessUUID := setupDiagnoseSession(t, storage)
			dh := &diagnoseHandlers{storage: storage}
			if _, ok := tc.args["item_id"]; !ok {
				tc.args["item_id"] = itemID
			}
			res, err := dh.suggestWorkflowAction(mcpkit.WithSessionUUID(context.Background(), sessUUID), mcptest.MakeToolReq(tc.args))
			require.NoError(t, err)
			assert.Equal(t, tc.want, mcptest.ParseResult(t, res)["error"].(map[string]interface{})["code"])
		})
	}

	t.Run("duplicate and cap", func(t *testing.T) {
		t.Parallel()
		storage := mcptest.NewTestBacklogStorage(t)
		itemID, sessUUID := setupDiagnoseSession(t, storage)
		dh := &diagnoseHandlers{storage: storage}
		ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)
		post := func(rec string) *mcpgo.CallToolResult {
			res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "recommendation": rec, "action_type": "operator_note"}))
			require.NoError(t, err)
			return res
		}
		require.False(t, post("same").IsError)
		dup := post("same")
		assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ParseResult(t, dup)["error"].(map[string]interface{})["code"])
		for i := 1; i < backlogdto.MaxActiveWorkflowSuggestions; i++ {
			require.False(t, post(fmt.Sprintf("rec %d", i)).IsError)
		}
		over := post("one too many")
		assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ParseResult(t, over)["error"].(map[string]interface{})["code"])
	})
}

func TestReportHarnessGap_should_RejectBadArgsAndCaps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args map[string]interface{}
	}{
		{"empty title", map[string]interface{}{"title": " ", "evidence": "e"}},
		{"empty evidence", map[string]interface{}{"title": "t", "evidence": ""}},
		{"title too long", map[string]interface{}{"title": strings.Repeat("t", maxHarnessGapTitleLen+1), "evidence": "e"}},
		{"evidence too long", map[string]interface{}{"title": "t", "evidence": strings.Repeat("e", maxHarnessGapEvidenceBytes+1)}},
		{"bad severity", map[string]interface{}{"title": "t", "evidence": "e", "severity": "critical"}},
		{"bad item id", map[string]interface{}{"item_id": "nope", "title": "t", "evidence": "e"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage := mcptest.NewTestBacklogStorage(t)
			itemID, _ := setupDiagnoseSession(t, storage)
			dh := &diagnoseHandlers{storage: storage}
			if _, ok := tc.args["item_id"]; !ok {
				tc.args["item_id"] = itemID
			}
			res, err := dh.reportHarnessGap(context.Background(), mcptest.MakeToolReq(tc.args))
			require.NoError(t, err)
			assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ParseResult(t, res)["error"].(map[string]interface{})["code"])
		})
	}

	t.Run("per-origin cap", func(t *testing.T) {
		t.Parallel()
		storage := mcptest.NewTestBacklogStorage(t)
		itemID, _ := setupDiagnoseSession(t, storage)
		dh := &diagnoseHandlers{storage: storage}
		for i := 0; i < maxOpenHarnessGapsPerOrigin; i++ {
			res, err := dh.reportHarnessGap(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "title": fmt.Sprintf("gap %d", i), "evidence": "e"}))
			require.NoError(t, err)
			require.False(t, res.IsError)
		}
		res, err := dh.reportHarnessGap(context.Background(), mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "title": "gap extra", "evidence": "e"}))
		require.NoError(t, err)
		assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ParseResult(t, res)["error"].(map[string]interface{})["code"])
	})
}

func TestSubmitDiagnosisResult_should_RejectLongSummaryAndMissingFiledItem(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		args map[string]interface{}
		code string
	}{
		{"long summary", map[string]interface{}{"summary": strings.Repeat("s", maxDiagnosisSummaryLen+1)}, mcpkit.ErrInvalidArgument},
		{"missing filed item", map[string]interface{}{"summary": "ok", "filed_item_id": "11111111-1111-4111-8111-111111111111"}, mcpkit.ErrItemNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storage := mcptest.NewTestBacklogStorage(t)
			itemID, sessUUID := setupDiagnoseSession(t, storage)
			dh := &diagnoseHandlers{storage: storage}
			tc.args["item_id"], tc.args["outcome"] = itemID, "BUG_FILED"
			res, err := dh.submitDiagnosisResult(mcpkit.WithSessionUUID(context.Background(), sessUUID), mcptest.MakeToolReq(tc.args))
			require.NoError(t, err)
			assert.Equal(t, tc.code, mcptest.ParseResult(t, res)["error"].(map[string]interface{})["code"])
		})
	}
}

func TestSuggestWorkflowAction_should_KeepBoth_When_SameTextProposesDifferentTargets(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	for _, target := range []string{"done", "archived"} {
		res, err := dh.suggestWorkflowAction(ctx, mcptest.MakeToolReq(map[string]interface{}{
			"item_id": itemID, "recommendation": "Close it out", "action_type": "transition_status", "target_status": target,
		}))
		require.NoError(t, err)
		require.False(t, res.IsError, target)
	}
	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	require.Len(t, backlogstore.ParseWorkflowSuggestions(item.WorkflowSuggestions), 2)
}
