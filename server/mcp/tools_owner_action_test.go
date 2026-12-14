package mcp

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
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
	assert.Equal(t, 1, idx)
	assert.JSONEq(t, `["record waiver","provide evidence","Waive criterion"]`, row.Options)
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

// storageGuidance reads the facts the dispatcher authorizes a guidance wake on,
// from the same store the tool writes to.
type storageGuidance struct{ storage *session.Storage }

func (g storageGuidance) Guidance(ctx context.Context, id string) (wakes.GuidanceFacts, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return wakes.GuidanceFacts{}, nil
	}
	row, err := g.storage.GetGuidanceRequest(ctx, parsed)
	if err != nil {
		return wakes.GuidanceFacts{}, err
	}
	return wakes.GuidanceFacts{Exists: true, AskerSessionUUID: row.AskerSessionUUID}, nil
}

// toolsClock keeps the dispatcher on the same instant the tool handlers stamp expiries from.
type toolsClock struct{ wakes.RealClock }

func (toolsClock) Now() time.Time { return wakeToolsNow }

func TestRequestOwnerAction_should_KeepTheRow_When_ARepeatAskCannotReArm(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)
	first := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))
	require.True(t, first["success"].(bool), "%v", first)
	armed := r.backend.scheduleCalls()[0]
	r.backend.live = []*domain.WakeTriggerData{{OwnerSessionUUID: sid, Spec: armed.Spec, Status: domain.WakeStatusPending}}
	r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error { return errors.New("store down") }

	again := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	assert.NotEqual(t, true, again["success"])
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(first["request_id"].(string)))
	require.NoError(t, err)
	assert.Equal(t, domain.GuidanceRequestStatusPending, row.Status())
}

// realDispatcherRig is a toolRig whose wake calls hit a real dispatcher, so the
// asker authorization runs.
func realDispatcherRig(t *testing.T) *toolRig {
	t.Helper()
	r := newToolRig(t)
	repo := session.NewTestEntRepository(t)
	d := wakes.NewDispatcher(wakes.Config{
		Clock: toolsClock{}, Store: repo, Steerer: noSteerer{}, Admission: denyAdmission{}, Owners: r.owners,
		Guidance: storageGuidance{r.storage}, Events: events.NewEventBus(16),
	})
	r.deps = &WakeToolDeps{Backend: d, Owners: r.owners}
	return r
}

func TestRequestOwnerAction_should_StayPendingAndArmWake_When_DispatcherAuthorizesTheAsker(t *testing.T) {
	t.Parallel()
	for name, waive := range map[string]bool{"plain": false, "waiver": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := realDispatcherRig(t)
			sid := uuid.New().String()
			r.owners.facts[sid] = liveOwner()
			itemID := itemWithCriteria(t, r, sid, domain.AcStatusPending)
			args := ownerActionArgs(itemID)
			if waive {
				args["waive_criterion_index"] = float64(0)
			}

			m := r.call(as(sid), mcpkit.ToolRequestOwnerAction, args)

			require.True(t, m["success"].(bool), "%v", m)
			row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(m["request_id"].(string)))
			require.NoError(t, err)
			assert.Equal(t, domain.GuidanceRequestStatusPending, row.Status())
			assert.Equal(t, sid, row.AskerSessionUUID)
			armed, err := r.deps.Backend.ListByOwner(context.Background(), sid)
			require.NoError(t, err)
			require.Len(t, armed, 1)
			assert.Equal(t, domain.GuidanceAnsweredSpec{GuidanceRequestID: row.ID}, armed[0].Spec)
		})
	}
}

func TestRequestOwnerAction_should_ReuseRowAndWake_When_SameSessionAsksAgain(t *testing.T) {
	t.Parallel()
	r := realDispatcherRig(t)
	sid := uuid.New().String()
	r.owners.facts[sid] = liveOwner()
	itemID := r.linkedItem(sid)

	first := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))
	again := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	require.True(t, first["success"].(bool), "%v", first)
	require.True(t, again["success"].(bool), "%v", again)
	assert.Equal(t, first["request_id"], again["request_id"])
	armed, err := r.deps.Backend.ListByOwner(context.Background(), sid)
	require.NoError(t, err)
	require.Len(t, armed, 1)
	require.NotNil(t, armed[0].ExpiresAt)
	assert.WithinDuration(t, wakeToolsNow.Add(7*24*time.Hour), *armed[0].ExpiresAt, time.Second, "an answer days later must still wake the asker")
}

// Two linked sessions asking the same text must each get their own row: sharing
// one would fail the second asker's authorization and cancel the first's request.
func TestRequestOwnerAction_should_NotShareARow_When_AnotherSessionAsksTheSameText(t *testing.T) {
	t.Parallel()
	r := realDispatcherRig(t)
	first, second := uuid.New().String(), uuid.New().String()
	r.owners.facts[first], r.owners.facts[second] = liveOwner(), liveOwner()
	itemID := r.linkedItem(first)
	_, err := r.storage.CreateItemSession(context.Background(), backlogdto.ItemSessionData{ItemID: itemID, SessionUUID: second, SessionRole: instance.SessionRoleWork})
	require.NoError(t, err)

	a := r.call(as(first), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))
	b := r.call(as(second), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	require.True(t, a["success"].(bool), "%v", a)
	require.True(t, b["success"].(bool), "%v", b)
	assert.NotEqual(t, a["request_id"], b["request_id"])
	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(a["request_id"].(string)))
	require.NoError(t, err)
	assert.Equal(t, domain.GuidanceRequestStatusPending, row.Status())
}
