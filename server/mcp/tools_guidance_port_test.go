package mcp

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/server/wakes"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

var _ mcpkit.GuidanceStore = (*mcptest.RecordingGuidanceStore)(nil)

// --- backlogHandlers: create_guidance_request / get_guidance_request ---

// --- peerHelpHandlers: request_help ---

func newPeerHelpRig(t *testing.T) (*toolRig, *mcptest.RecordingGuidanceStore) {
	t.Helper()
	f := mcptest.NewRecordingGuidanceStore()
	r := newToolRigWithGuidance(t, func(*session.Storage) mcpkit.GuidanceStore { return f })
	r.owners.facts["A"], r.owners.facts["B"] = liveOwner(), liveOwner()
	return r, f
}

func TestRequestHelp_should_WriteAShortAnswerSessionRow_When_PeerIsHuman(t *testing.T) {
	t.Parallel()
	r, f := newPeerHelpRig(t)

	m := r.call(as("A"), mcpkit.ToolRequestHelp, askArgs("human"))

	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, f.CreateRes.ID, m["request_id"])
	require.Len(t, f.CreateCalls, 1)
	assert.Equal(t, domain.RequestScopeSession, f.CreateCalls[0].Scope)
	assert.Equal(t, "A", f.CreateCalls[0].SessionUUID)
	assert.Equal(t, domain.QuestionTypeShortAnswer, f.CreateCalls[0].QuestionType)
	assert.Equal(t, "How do I run the linter?", f.CreateCalls[0].QuestionText)
	assert.Empty(t, f.MirroredReqs)
}

func TestRequestHelp_should_WriteAMirroredPeerRowWithThePerAskerCap_When_PeerIsASession(t *testing.T) {
	t.Parallel()
	r, f := newPeerHelpRig(t)

	m := r.call(as("A"), mcpkit.ToolRequestHelp, askArgs("B"))

	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, f.MirroredRes.ID, m["request_id"])
	require.Len(t, f.MirroredReqs, 1)
	assert.Empty(t, f.CreateCalls)
	req := f.MirroredReqs[0].Params()
	assert.Equal(t, "A", req.AskerSessionUUID)
	assert.Equal(t, "B", req.AnswererSessionUUID)
	assert.Equal(t, domain.QuestionSourcePeer, req.Source)
	assert.Equal(t, []int{r.backend.Limits().PeerOpenPerAsker}, f.MirroredCaps)
}

func TestRequestHelp_should_MapStoreErrors_When_CreateFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		peer     string
		setup    func(*mcptest.RecordingGuidanceStore)
		wantCode string
	}{
		{"human cap", "human", func(f *mcptest.RecordingGuidanceStore) { f.CreateErr = domain.ErrPendingCapExceeded }, mcpkit.CodeCapExceeded},
		{"human other", "human", func(f *mcptest.RecordingGuidanceStore) { f.CreateErr = errors.New("boom") }, mcpkit.ErrInternalError},
		{"peer cap", "B", func(f *mcptest.RecordingGuidanceStore) { f.MirroredErr = domain.ErrPendingCapExceeded }, mcpkit.CodeCapExceeded},
		{"peer other", "B", func(f *mcptest.RecordingGuidanceStore) { f.MirroredErr = errors.New("boom") }, mcpkit.ErrInternalError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, f := newPeerHelpRig(t)
			tt.setup(f)
			m := r.call(as("A"), mcpkit.ToolRequestHelp, askArgs(tt.peer))
			assert.Equal(t, tt.wantCode, mcptest.ResultCode(m))
			assert.Empty(t, r.backend.scheduleCalls(), "no wake is armed when the row was not created")
			assert.Empty(t, f.CancelIDs)
		})
	}
}

func TestRequestHelp_should_WithdrawTheRow_When_TheAnswerWakeCannotBeArmed(t *testing.T) {
	t.Parallel()
	for _, cancelErr := range []error{nil, errors.New("cancel failed")} {
		r, f := newPeerHelpRig(t)
		f.CancelErr = cancelErr
		r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error { return errors.New("no wake") }

		m := r.call(as("A"), mcpkit.ToolRequestHelp, askArgs("human"))

		assert.False(t, m["success"].(bool), "%v", m)
		id, err := uuid.Parse(f.CreateRes.ID)
		require.NoError(t, err)
		assert.Equal(t, []uuid.UUID{id}, f.CancelIDs)
		assert.Equal(t, []string{helpAbortReason}, f.CancelReasons)
	}
}

// --- peerHelpHandlers: request_owner_action ---

func ownerActionRig(t *testing.T) (*toolRig, *mcptest.RecordingGuidanceStore, string) {
	t.Helper()
	r, f := newPeerHelpRig(t)
	f.Item = backlogdto.BacklogItemData{Title: "item"}
	return r, f, uuid.NewString()
}

func TestRequestOwnerAction_should_CheckLinkThenItemThenCreateAnItemScopedRow(t *testing.T) {
	t.Parallel()
	r, f, itemID := ownerActionRig(t)

	m := r.call(as("A"), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))

	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, [][2]string{{"A", itemID}}, f.LinkCalls)
	assert.Equal(t, []string{itemID}, f.ItemCalls)
	require.Len(t, f.CreateCalls, 1)
	in := f.CreateCalls[0]
	assert.Equal(t, domain.RequestScopeBacklogItem, in.Scope)
	require.NotNil(t, in.ItemID)
	assert.Equal(t, itemID, in.ItemID.String())
	assert.Equal(t, "A", in.AskerSessionUUID)
	assert.Equal(t, domain.QuestionTypeMultipleChoice, in.QuestionType)
	assert.JSONEq(t, `["record waiver","provide evidence"]`, in.Options)
	assert.Equal(t, f.CreateRes.ID, m["request_id"])
}

func TestRequestOwnerAction_should_MapLinkAndItemStoreErrors_And_CreateNothing(t *testing.T) {
	t.Parallel()
	archived := time.Now()
	tests := []struct {
		name      string
		setup     func(*mcptest.RecordingGuidanceStore)
		wantCode  string
		wantItems int
	}{
		{"link store failure", func(f *mcptest.RecordingGuidanceStore) { f.LinkErr = errors.New("db down") }, mcpkit.ErrInternalError, 0},
		{"link not found then item missing", func(f *mcptest.RecordingGuidanceStore) {
			f.LinkErr, f.ItemErrs = domain.ErrNotFound, []error{domain.ErrNotFound}
		}, mcpkit.ErrItemNotFound, 1},
		{"link not found, item exists", func(f *mcptest.RecordingGuidanceStore) { f.LinkErr = domain.ErrNotFound }, mcpkit.ErrPermissionDenied, 1},
		{"item load failure", func(f *mcptest.RecordingGuidanceStore) { f.ItemErrs = []error{errors.New("boom")} }, mcpkit.ErrInternalError, 1},
		{"archived item", func(f *mcptest.RecordingGuidanceStore) { f.Item.ArchivedAt = &archived }, mcpkit.ErrPermissionDenied, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, f, itemID := ownerActionRig(t)
			tt.setup(f)
			m := r.call(as("A"), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))
			assert.Equal(t, tt.wantCode, mcptest.ResultCode(m), "%v", m)
			assert.Len(t, f.ItemCalls, tt.wantItems)
			assert.Empty(t, f.CreateCalls)
			assert.Empty(t, r.backend.scheduleCalls())
		})
	}
}

func TestRequestOwnerAction_should_ReadTheItemAgainForAWaiver_And_FailOnItsError(t *testing.T) {
	t.Parallel()
	r, f, itemID := ownerActionRig(t)
	f.ItemErrs = []error{nil, errors.New("boom")}
	args := ownerActionArgs(itemID)
	args["waive_criterion_index"] = float64(0)

	m := r.call(as("A"), mcpkit.ToolRequestOwnerAction, args)

	assert.Equal(t, mcpkit.ErrInternalError, mcptest.ResultCode(m))
	assert.Equal(t, []string{itemID, itemID}, f.ItemCalls, "link check item read, then the waiver read")
	assert.Empty(t, f.CreateCalls)
}

func TestRequestOwnerAction_should_MapCreateErrors_And_WithdrawTheRowWhenNoWakeCanBeArmed(t *testing.T) {
	t.Parallel()
	t.Run("cap exceeded", func(t *testing.T) {
		t.Parallel()
		r, f, itemID := ownerActionRig(t)
		f.CreateErr = domain.ErrPendingCapExceeded
		assert.Equal(t, mcpkit.ErrPendingCapExceeded, mcptest.ResultCode(r.call(as("A"), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))))
		assert.Empty(t, f.CancelIDs)
	})
	t.Run("other create error", func(t *testing.T) {
		t.Parallel()
		r, f, itemID := ownerActionRig(t)
		f.CreateErr = errors.New("boom")
		assert.Equal(t, mcpkit.ErrInternalError, mcptest.ResultCode(r.call(as("A"), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))))
	})
	t.Run("wake refused", func(t *testing.T) {
		t.Parallel()
		r, f, itemID := ownerActionRig(t)
		r.backend.scheduleErr = func(int, wakes.ScheduleRequest) error { return errors.New("no wake") }
		m := r.call(as("A"), mcpkit.ToolRequestOwnerAction, ownerActionArgs(itemID))
		assert.False(t, m["success"].(bool), "%v", m)
		id, err := uuid.Parse(f.CreateRes.ID)
		require.NoError(t, err)
		assert.Equal(t, []uuid.UUID{id}, f.CancelIDs)
		assert.Equal(t, []string{helpAbortReason}, f.CancelReasons)
	})
}
