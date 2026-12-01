package backlogtools

import (
	"context"
	"testing"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

func TestUnmetAcCriteriaError_should_TreatWaivedAsSatisfied(t *testing.T) {
	t.Parallel()
	mk := func(statuses ...domain.AcStatus) *backlogdto.BacklogItemData {
		cs := make([]domain.AcCriterion, len(statuses))
		for i, s := range statuses {
			cs[i] = domain.AcCriterion{Index: i, Text: "c", Status: s}
		}
		raw, err := domain.SerializeAcCriteria(cs)
		require.NoError(t, err)
		return &backlogdto.BacklogItemData{AcceptanceCriteria: raw}
	}
	assert.NoError(t, unmetAcCriteriaError(mk(domain.AcStatusDone, domain.AcStatusWaived)))
	assert.Error(t, unmetAcCriteriaError(mk(domain.AcStatusWaived, domain.AcStatusPending)))
}

func triageACReq(itemID string, status string) mcpgo.CallToolRequest {
	return mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID,
		"summary": "s",
		"acceptance_criteria": []interface{}{
			map[string]interface{}{"index": float64(0), "text": "rewritten", "status": status},
		},
	})
}

func TestSubmitTriageResult_should_RejectWaivedStatus_When_AgentSubmitsAC(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupTriageSession(t, storage)
	h := &BacklogHandlers{storage: storage}

	res, err := h.submitTriageResult(mcpkit.WithSessionUUID(context.Background(), sessUUID), triageACReq(itemID, "waived"))

	require.NoError(t, err)
	require.Len(t, res.Content, 1)
	assert.Contains(t, res.Content[0].(mcpgo.TextContent).Text, "INVALID_ARGUMENT")
}

func TestSubmitTriageResult_should_KeepOwnerWaiver_When_AgentRewritesWaivedCriterion(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupTriageSession(t, storage)
	ac, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "orig", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	_, err = storage.UpdateBacklogItem(context.Background(), itemID, backlogdto.BacklogItemUpdate{AcceptanceCriteria: &ac}, nil)
	require.NoError(t, err)
	require.NoError(t, storage.WaiveAcCriterion(context.Background(), itemID, 0, "owner call"))
	h := &BacklogHandlers{storage: storage}

	_, err = h.submitTriageResult(mcpkit.WithSessionUUID(context.Background(), sessUUID), triageACReq(itemID, "pending"))

	require.NoError(t, err)
	item, err := storage.GetBacklogItem(context.Background(), itemID)
	require.NoError(t, err)
	got, err := domain.ParseAcCriteria(item.AcceptanceCriteria)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, domain.AcStatusWaived, got[0].Status)
	assert.Equal(t, "owner call", got[0].WaiverReason)
}

func TestWaiveAcCriterion_should_RequireReason_AndSurviveAgentProgressUpdates(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	ctx := context.Background()
	raw, err := domain.SerializeAcCriteria([]domain.AcCriterion{{Index: 0, Text: "mac proof", Status: domain.AcStatusPending}})
	require.NoError(t, err)
	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "w", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: raw})
	require.NoError(t, err)

	require.ErrorIs(t, storage.WaiveAcCriterion(ctx, item.ID, 0, "  "), backlogdto.ErrWaiverReasonRequired)
	require.NoError(t, storage.WaiveAcCriterion(ctx, item.ID, 0, "no mac hardware"))
	require.ErrorIs(t, storage.UpdateAcCriterionStatus(ctx, item.ID, 0, "done", ""), backlogdto.ErrAcCriterionWaived)
	require.ErrorIs(t, storage.WaiveAcCriterion(ctx, item.ID, 5, "x"), backlogdto.ErrAcCriterionOutOfRange)

	got, err := storage.GetBacklogItem(ctx, item.ID)
	require.NoError(t, err)
	cs, err := domain.ParseAcCriteria(got.AcceptanceCriteria)
	require.NoError(t, err)
	assert.Equal(t, domain.AcStatusWaived, cs[0].Status)
	assert.Equal(t, "no mac hardware", cs[0].WaiverReason)
	assert.NoError(t, unmetAcCriteriaError(got))
}
