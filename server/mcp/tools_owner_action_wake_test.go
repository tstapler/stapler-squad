package mcp

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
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
}
