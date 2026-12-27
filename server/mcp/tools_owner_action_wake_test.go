package mcp

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

// storageGuidance feeds the real dispatcher's asker check from real storage.
type storageGuidance struct{ storage *session.Storage }

func (g storageGuidance) Guidance(ctx context.Context, id string) (wakes.GuidanceFacts, error) {
	parsed, err := uuid.Parse(id)
	if err != nil {
		return wakes.GuidanceFacts{}, err
	}
	row, err := g.storage.GetGuidanceRequest(ctx, parsed)
	if err != nil {
		return wakes.GuidanceFacts{}, err
	}
	// These rows are item-scoped, so production's session-scope fallback is empty.
	return wakes.GuidanceFacts{Exists: true, AskerSessionUUID: row.AskerSessionUUID}, nil
}

// withRealDispatcher swaps the fake wake backend, which authorizes nothing.
func (r *toolRig) withRealDispatcher() *toolRig {
	d := wakes.NewDispatcher(wakes.Config{Store: r.repo, Events: events.NewEventBus(8), Guidance: storageGuidance{r.storage}})
	r.deps.Backend = d
	return r
}

func (r *toolRig) pendingRow(m map[string]any) string {
	r.t.Helper()
	require.True(r.t, m["success"].(bool), "%v", m)
	id := uuid.MustParse(m["request_id"].(string))
	row, err := r.storage.GetGuidanceRequest(context.Background(), id)
	require.NoError(r.t, err)
	assert.Nil(r.t, row.CancelledAt)
	return row.ID
}

func TestRequestOwnerAction_should_ArmAnswerWake_WithRealAuthCheck(t *testing.T) {
	t.Parallel()
	r := newToolRig(t).withRealDispatcher()
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)

	first := r.pendingRow(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
	// A retry of the same ask resolves to the same row and must not cancel it.
	again := r.pendingRow(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
	assert.Equal(t, first, again)

	row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(first))
	require.NoError(t, err)
	assert.Equal(t, sid, row.AskerSessionUUID)
	r.assertOneAnswerWake(sid, first)
}

func TestRequestOwnerAction_should_KeepBothRows_When_TwoSessionsAskTheSameQuestion(t *testing.T) {
	t.Parallel()
	r := newToolRig(t).withRealDispatcher()
	a, b := uuid.New().String(), uuid.New().String()
	itemID := r.linkedItem(a)
	r.linkSession(itemID, b)

	rowA := r.pendingRow(r.call(as(a), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
	rowB := r.pendingRow(r.call(as(b), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))

	assert.NotEqual(t, rowA, rowB)
	stillA, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(rowA))
	require.NoError(t, err)
	assert.Nil(t, stillA.CancelledAt)
	assert.Equal(t, a, stillA.AskerSessionUUID)
	r.assertOneAnswerWake(a, rowA)
	r.assertOneAnswerWake(b, rowB)
}

func (r *toolRig) assertOneAnswerWake(owner, requestID string) {
	r.t.Helper()
	armed, err := r.deps.Backend.ListByOwner(context.Background(), owner)
	require.NoError(r.t, err)
	require.Len(r.t, armed, 1)
	assert.Equal(r.t, domain.GuidanceAnsweredSpec{GuidanceRequestID: requestID}, armed[0].Spec)
}

func TestRequestOwnerAction_should_KeepTheRow_When_ARepeatAskCannotReArm(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	itemID := r.linkedItem(sid)
	first := r.pendingRow(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
	armed := r.backend.scheduleCalls()[0]
	r.backend.live = []*domain.WakeTriggerData{{OwnerSessionUUID: sid, Spec: armed.Spec, Status: domain.WakeStatusPending}}
	r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error { return errors.New("store down") }

	again := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	assert.Equal(t, first, r.pendingRow(again))
}

func TestRequestOwnerAction_should_CancelOnlyWhenNoLiveWakeIsVerified_When_ArmingFails(t *testing.T) {
	t.Parallel()
	armed := func(id string, status domain.WakeStatus) []*domain.WakeTriggerData {
		return []*domain.WakeTriggerData{{Spec: domain.GuidanceAnsweredSpec{GuidanceRequestID: id}, Status: status}}
	}
	for name, tc := range map[string]struct {
		live      func(requestID string) []*domain.WakeTriggerData
		listErr   error
		cancelled bool
	}{
		"no wake":                  {live: func(string) []*domain.WakeTriggerData { return nil }, cancelled: true},
		"terminal wake":            {live: func(id string) []*domain.WakeTriggerData { return armed(id, domain.WakeStatusCancelled) }, cancelled: true},
		"wake for another request": {live: func(string) []*domain.WakeTriggerData { return armed(uuid.NewString(), domain.WakeStatusPending) }, cancelled: true},
		"lookup fails":             {live: func(string) []*domain.WakeTriggerData { return nil }, listErr: errors.New("store down")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newToolRig(t)
			sid := uuid.New().String()
			itemID := r.linkedItem(sid)
			id := r.pendingRow(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
			live := tc.live(id)
			for _, w := range live {
				w.OwnerSessionUUID = sid // the fake lists by owner
			}
			r.backend.live, r.backend.listErr = live, tc.listErr
			r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error { return errors.New("store down") }

			again := r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

			assert.NotEqual(t, true, again["success"])
			row, err := r.storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
			require.NoError(t, err)
			assert.Equal(t, tc.cancelled, row.CancelledAt != nil)
		})
	}
}

func TestRequestOwnerAction_should_ArmASevenDayWake_While_RequestHelpKeepsItsOwnTTL(t *testing.T) {
	t.Parallel()
	r := newToolRig(t)
	sid := uuid.New().String()
	r.owners.facts[sid] = liveOwner()
	itemID := r.linkedItem(sid)

	r.pendingRow(r.call(as(sid), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID)))
	r.pendingRow(r.call(as(sid), mcpkit.ToolRequestHelp, askArgs("human")))

	calls := r.backend.scheduleCalls()
	require.Len(t, calls, 2)
	assert.Equal(t, wakeToolsNow.Add(wakes.CeilingExpiresHorizon), *calls[0].ExpiresAt, "an answer days later must still wake the asker")
	assert.Equal(t, wakeToolsNow.Add(domain.PeerHelpTTL), *calls[1].ExpiresAt)
}
