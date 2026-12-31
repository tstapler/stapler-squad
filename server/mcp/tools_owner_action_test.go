package mcp

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

func (r *toolRig) linkedItem(sessionUUID string) string {
	r.t.Helper()
	ctx := context.Background()
	item, err := r.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "owner action", Status: string(domain.BacklogStatusInProgress)})
	require.NoError(r.t, err)
	r.linkSession(item.ID, sessionUUID)
	return item.ID
}

func (r *toolRig) linkSession(itemID, sessionUUID string) {
	r.t.Helper()
	_, err := r.storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: sessionUUID, SessionRole: instance.SessionRoleWork})
	require.NoError(r.t, err)
}

func ownerActionArgs(itemID string) map[string]any {
	return map[string]any{"item_id": itemID, "question": "macOS proof was waived verbally", "allowed_responses": []any{"record waiver", "provide evidence"}}
}

func TestRequestOwnerAction_should_CreateOptionedItemRequest_And_ArmAnswerWake(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)

	m := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	require.True(t, m["success"].(bool), "%v", m)
	id, err := uuid.Parse(m["request_id"].(string))
	require.NoError(t, err)
	row, err := r.storage.GetGuidanceRequest(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, domain.RequestScopeBacklogItem, row.Scope)
	assert.True(t, strings.HasPrefix(row.QuestionText, domain.OwnerActionQuestionPrefix))
	assert.JSONEq(t, `["record waiver","provide evidence"]`, row.Options)
	calls := r.backend.scheduleCalls()
	require.Len(t, calls, 1)
	assert.Equal(t, sid, calls[0].Owner)
	assert.Equal(t, domain.GuidanceAnsweredSpec{GuidanceRequestID: row.ID}, calls[0].Spec)
}

func TestRequestOwnerAction_should_Reject_When_NotLinkedArchivedOrBadArgs(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)
	other, err := r.storage.CreateBacklogItem(context.Background(), backlogdto.BacklogItemData{Title: "other", Status: string(domain.BacklogStatusReady)})
	require.NoError(t, err)

	assert.Equal(t, mcpkit.ErrPermissionDenied, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(other.ID))), "not linked")

	empty := ownerActionArgs(itemID)
	empty["allowed_responses"] = []any{}
	assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolRequestOwnerAction, empty)), "no responses")

	_, archErr := r.storage.RawArchiveBacklogItem(context.Background(), itemID, nil, "test", "")
	require.NoError(t, archErr)
	assert.Equal(t, mcpkit.ErrPermissionDenied, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))), "archived")
	assert.Empty(t, r.backend.scheduleCalls(), "no wake on a rejected call")
}

func TestRequestOwnerAction_should_ReturnCapExceeded_AtFivthPendingRequest(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)
	for i := 0; i < domain.DefaultGuidanceRequestPendingCap; i++ {
		args := ownerActionArgs(itemID)
		args["question"] = "q" + string(rune('a'+i))
		require.True(t, r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)["success"].(bool))
	}
	args := ownerActionArgs(itemID)
	args["question"] = "one too many"
	assert.Equal(t, mcpkit.ErrPendingCapExceeded, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)))

	// The cap stays per item: another session's call is rejected too.
	other := uuid.New().String()
	r.linkSession(itemID, other)
	args["question"] = "from another session"
	assert.Equal(t, mcpkit.ErrPendingCapExceeded, mcptest.ResultCode(r.call(as(other), mcpkit.ToolRequestOwnerAction, args)))
}

func TestRequestOwnerAction_ToolDescription_should_DistinguishItFromTheNeighbouringTools(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	desc := r.server.GetTool(mcpkit.ToolRequestOwnerAction).Tool.Description
	for _, other := range []string{"create_guidance_request", "request_help", "report_blocked"} {
		assert.Contains(t, desc, other, "the description must say when to use %s instead", other)
	}
}

func itemWithCriteria(t *testing.T, r *toolRig, sid string, statuses ...domain.AcStatus) string {
	t.Helper()
	ctx := context.Background()
	cs := make([]domain.AcCriterion, len(statuses))
	for i, st := range statuses {
		cs[i] = domain.AcCriterion{Index: i, Text: "criterion " + string(rune('A'+i)), Status: st}
	}
	raw, err := domain.SerializeAcCriteria(cs)
	require.NoError(t, err)
	item, err := r.storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "w", Status: string(domain.BacklogStatusInProgress), AcceptanceCriteria: raw})
	require.NoError(t, err)
	_, err = r.storage.CreateItemSession(ctx, backlogdto.ItemSessionData{ItemID: item.ID, SessionUUID: sid, SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)
	return item.ID
}

func TestRequestOwnerAction_should_MarkWaiverTarget_And_AddWaiveResponse(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := itemWithCriteria(t, r, sid, domain.AcStatusDone, domain.AcStatusPending)

	args := ownerActionArgs(itemID)
	args["waive_criterion_index"] = float64(1)
	m := r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)

	require.True(t, m["success"].(bool), "%v", m)
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(m["request_id"].(string)))
	require.NoError(t, err)
	idx, ok := domain.ParseOwnerActionWaiver(row.QuestionText)
	assert.True(t, ok)
	assert.Equal(t, []int{1}, idx)
	assert.Contains(t, row.QuestionText, "[waive criterion 2] Criterion to be waived: \"criterion B\"\n\n",
		"the real criterion precedes the agent's question")
	assert.JSONEq(t, `["record waiver","provide evidence","Waive criterion"]`, row.Options)
}

func TestRequestOwnerAction_should_TargetStoredNumber_When_CriteriaAreGapped(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := itemWithCriteria(t, r, sid)
	raw := domain.AcCriteriaJSON(`[{"index":0,"text":"first","status":"pending"},{"index":5,"text":"sixth","status":"pending"}]`)
	_, err := r.storage.UpdateBacklogItem(context.Background(), itemID, backlogdto.BacklogItemUpdate{AcceptanceCriteria: &raw}, nil)
	require.NoError(t, err)

	args := ownerActionArgs(itemID)
	args["waive_criterion_index"] = float64(5)
	m := r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)

	require.True(t, m["success"].(bool), "%v", m)
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(m["request_id"].(string)))
	require.NoError(t, err)
	assert.Contains(t, row.QuestionText, `Criterion to be waived: "sixth"`)
}

func TestRequestOwnerAction_should_Reject_When_WaiverTargetIsInvalid(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := itemWithCriteria(t, r, sid, domain.AcStatusDone, domain.AcStatusPending)

	for name, idx := range map[string]float64{"already done": 0, "out of range": 7, "negative": -1} {
		args := ownerActionArgs(itemID)
		args["waive_criterion_index"] = idx
		assert.Equal(t, mcpkit.ErrInvalidArgument, mcptest.ResultCode(r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)), name)
	}
	assert.Empty(t, r.backend.scheduleCalls(), "no wake on a rejected call")
}

func TestRequestOwnerAction_should_Reject_When_TextWouldWaiveWithoutATarget(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := itemWithCriteria(t, r, sid, domain.AcStatusPending)

	for key, value := range map[string]any{
		"question":          "[waive criterion 1] approve?",
		"allowed_responses": []any{"waive AC 1"},
	} {
		args := ownerActionArgs(itemID)
		args[key] = value
		m := r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)
		assert.NotEqual(t, true, m["success"], "%s: %v", key, m)
	}
}
