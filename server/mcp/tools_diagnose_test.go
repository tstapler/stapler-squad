package mcp

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/envtest"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

func setupDiagnoseSession(t *testing.T, storage *session.Storage) (itemID, sessionUUID string) {
	t.Helper()
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{
		Title:  "Diagnose me",
		Status: string(domain.BacklogStatusReview),
	})
	require.NoError(t, err)

	sessUUID := uuid.New().String()
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: sessUUID,
		SessionRole: instance.SessionRoleDiagnose,
	})
	require.NoError(t, err)

	return item.ID, sessUUID
}

func TestSubmitDiagnosisResult_should_RecordActivityNote_When_CallerIsDiagnoseRole(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID,
		"outcome": "BUG_FILED",
		"summary": "Found a tmux session collision, filed as X.",
	})

	result, err := dh.submitDiagnosisResult(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)

	notes, err := storage.ListActivityNotesForItem(context.Background(), itemID)
	require.NoError(t, err)
	require.Len(t, notes, 1)
	assert.Contains(t, notes[0].Message, "BUG_FILED")
	assert.Contains(t, notes[0].Message, "tmux session collision")
}

// TestSubmitDiagnosisResult_should_PublishItemLinkedNotification_When_EventBusWired
// guards the fix for "diagnose outcomes never show up in notifications":
// submit_diagnosis_result must publish a real, outcome-specific notification
// carrying metadata["item_id"] (so the UI renders "View in Backlog" instead
// of a dead-end link to the hidden, one-shot diagnostic session) rather than
// leaving the generic, uninformative "Session Completed" push as the only
// signal a completed dispatch ever produces.
func TestSubmitDiagnosisResult_should_PublishItemLinkedNotification_When_EventBusWired(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	bus := events.NewEventBus(10)
	dh := &diagnoseHandlers{storage: storage, eventBus: bus}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	eventsCh, _ := bus.Subscribe(ctx)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID,
		"outcome": "BUG_FILED",
		"summary": "Found a tmux session collision, filed as X.",
	})

	result, err := dh.submitDiagnosisResult(ctx, req)
	require.NoError(t, err)
	require.NotNil(t, result)

	select {
	case ev := <-eventsCh:
		require.NotNil(t, ev)
		assert.Equal(t, events.EventNotification, ev.Type)
		assert.Equal(t, "Diagnosis: bug filed", ev.NotificationTitle)
		assert.Contains(t, ev.NotificationMessage, "tmux session collision")
		assert.Equal(t, itemID, ev.NotificationMetadata["item_id"])
	case <-time.After(100 * time.Millisecond):
		t.Error("expected a diagnosis-result notification to be published within 100ms")
	}
}

func TestSubmitDiagnosisResult_should_RejectWrongRole_When_CallerIsWorkSession(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupReviewSession(t, storage) // review role, not diagnose
	dh := &diagnoseHandlers{storage: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)

	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id": itemID,
		"outcome": "NOTE_ONLY",
		"summary": "inconclusive",
	})

	result, err := dh.submitDiagnosisResult(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool), "a review-role session must not be able to submit a diagnosis result")
	errObj := m["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrPermissionDenied, errObj["code"])
}

// TestNudgeSession_should_Refuse_When_NudgeCapAlreadyReached is AC4's direct
// regression guard at the MCP tool boundary: even if a caller ignores the
// dispatch prompt's instructions, the tool itself refuses once the cap is hit.
func TestNudgeSession_should_Refuse_When_NudgeCapAlreadyReached(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.DiagnoseNudgeFeatureFlag, true))
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	ctx := context.Background()

	applied, err := repo.MarkStuck(ctx, itemID, domain.StuckReasonBouncing, domain.BacklogStatusReview, "bouncing")
	require.NoError(t, err)
	require.True(t, applied, "MarkStuck's expectedStatus must match setupDiagnoseSession's item status (review)")
	const maxAttempts = int32(3)
	_, err = repo.RecordDiagnoseNudgeAttempt(ctx, itemID, domain.StuckReasonBouncing, maxAttempts, nil)
	require.NoError(t, err)

	dh := &diagnoseHandlers{storage: storage}
	reqCtx := mcpkit.WithSessionUUID(ctx, sessUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id":      itemID,
		"session_id":   uuid.New().String(),
		"stuck_reason": string(domain.StuckReasonBouncing),
		"message":      "please continue",
	})

	result, err := dh.nudgeSession(reqCtx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool), "nudge must be refused once the cap is reached")
	errObj := m["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrPermissionDenied, errObj["code"])
}

// TestNudgeSession_should_Refuse_When_FeatureFlagDisabled is AC3's direct
// regression guard at the MCP tool boundary (gap #3, config.DiagnoseNudgeFeatureFlag):
// with the kill switch left at its default (off), diagnose_nudge_session must
// refuse the write before it ever reaches the cap/cooldown or live-target
// checks — proven here by NOT wiring a live target at all (dh.live is nil,
// which the target-not-live path would also reject with a different code) and
// asserting on the specific disabled-flag message, not just the shared
// PERMISSION_DENIED code.
func TestNudgeSession_should_Refuse_When_FeatureFlagDisabled(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)

	dh := &diagnoseHandlers{storage: storage, live: nil}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id":      itemID,
		"session_id":   uuid.New().String(),
		"stuck_reason": string(domain.StuckReasonBouncing),
		"message":      "please continue",
	})

	result, err := dh.nudgeSession(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool), "nudge must be refused while diagnose_nudge_enabled is off")
	errObj := m["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrPermissionDenied, errObj["code"])
	assert.Equal(t, diagnoseNudgeDisabledMessage, errObj["message"], "must be refused specifically by the kill switch, not the (also-true) not-live path")
}

// TestClaimNudgeAttemptForWrite_RefusesSecondAttempt is gap #4's direct
// regression guard: the duplicate-write guard must refuse a second write
// attempt from the same dispatched diagnostic session, independent of the
// item-level cap/cooldown (checkNudgeCapForWrite) — a single dispatch whose
// LLM retries after an ambiguous MCP response must not get a second write.
func TestClaimNudgeAttemptForWrite_RefusesSecondAttempt(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	_, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	ctx := context.Background()

	firstRes := dh.claimNudgeAttemptForWrite(ctx, sessUUID)
	assert.Nil(t, firstRes, "the first attempt from a fresh dispatch must be allowed through (nil result)")

	secondRes := dh.claimNudgeAttemptForWrite(ctx, sessUUID)
	require.NotNil(t, secondRes, "a second attempt from the same dispatched session must be refused")
	m := mcptest.ParseResult(t, secondRes)
	assert.False(t, m["success"].(bool))
	errObj := m["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrPermissionDenied, errObj["code"])
	assert.Equal(t, diagnoseNudgeAlreadyAttemptedMessage, errObj["message"])
}

func TestNudgeSession_should_Refuse_When_TargetSessionNotLive(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	require.NoError(t, config.LoadConfig().SetFeatureFlag(config.DiagnoseNudgeFeatureFlag, true))
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)

	dh := &diagnoseHandlers{storage: storage, live: nil}
	ctx := mcpkit.WithSessionUUID(context.Background(), sessUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{
		"item_id":      itemID,
		"session_id":   uuid.New().String(),
		"stuck_reason": string(domain.StuckReasonBouncing),
		"message":      "please continue",
	})

	result, err := dh.nudgeSession(ctx, req)
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool), "nudge must be refused with no live-instance lookup available")
	errObj := m["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrSessionNotFound, errObj["code"])
}

// NDG-12: the gate now honours ctx, so a cancelled request ctx reaches
// resolveNudgeTarget as a context error. It must surface as a defined
// internal error with no write, not as a "not idle" or permission refusal.
func TestWriteNudge_CancelledRequestCtx_ClassifiedCleanly(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	pm := &recordingPM{}
	target := instance.NewStartedInstanceForTest(t, "nudge-cancel-target", pm)
	live := &fakeLiveInstanceFinder{instances: map[string]*instance.Instance{"target-1": target}}
	dh := &diagnoseHandlers{storage: storage, live: live, nudgeGate: ctxHonouringNudgeGate{}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, res := dh.resolveNudgeTarget(ctx, nudgeSessionArgs{targetSessionID: "target-1"})

	require.NotNil(t, res)
	assert.Nil(t, got)
	errObj := mcptest.ParseResult(t, res)["error"].(map[string]interface{})
	assert.Equal(t, mcpkit.ErrInternalError, errObj["code"])
	assert.Contains(t, errObj["message"], "context canceled")
	assert.NotContains(t, errObj["message"], "not idle")
	assert.Empty(t, pm.writes())
}

func TestResetRemediation_should_ReArmParkedRow_ThenRefuseDuringCooldown(t *testing.T) {
	envtest.NewIsolatedStateDir(t)
	repo := session.NewTestEntRepository(t)
	storage, err := session.NewStorageWithRepository(repo)
	require.NoError(t, err)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	ctx := context.Background()
	reason := domain.StuckReasonBouncing

	applied, err := repo.MarkStuck(ctx, itemID, reason, domain.BacklogStatusReview, "bouncing")
	require.NoError(t, err)
	require.True(t, applied)
	parkedAt := time.Now().Add(time.Hour)
	_, err = storage.RecordRemediationAttempt(ctx, itemID, reason, session.MaxRemediationAttempts, &parkedAt)
	require.NoError(t, err)

	dh := &diagnoseHandlers{storage: storage}
	reqCtx := mcpkit.WithSessionUUID(ctx, sessUUID)
	req := mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "stuck_reason": string(reason)})

	first := mustCall(t, dh.resetRemediation, reqCtx, req)
	require.False(t, first.IsError, "first re-arm of a parked row must succeed: %+v", first.Content)

	rows, err := storage.FindOpenStuckStates(ctx)
	require.NoError(t, err)
	found := false
	for _, r := range rows {
		if r.ItemID == itemID && r.Reason == reason {
			found = true
			assert.Zero(t, r.RemediationAttempts, "reset must clear the attempt counter so the gate is due again")
		}
	}
	require.True(t, found, "the stuck row must still be open after a reset")

	// The re-arm is charged against the shared nudge cap, so it cannot loop.
	m := mcptest.ParseResult(t, mustCall(t, dh.resetRemediation, reqCtx, req))
	require.False(t, m["success"].(bool), "an immediate second re-arm must hit the cooldown")
	assert.Equal(t, mcpkit.ErrPermissionDenied, m["error"].(map[string]interface{})["code"])
}

func TestResetRemediation_should_RefuseReasonsThatNeedAHuman(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := setupDiagnoseSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}

	for _, reason := range []domain.StuckReason{domain.StuckReasonReworkCap, domain.StuckReasonBounceCapExhausted, domain.StuckReasonPlanNotApproved} {
		req := mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "stuck_reason": string(reason)})
		m := mcptest.ParseResult(t, mustCall(t, dh.resetRemediation, mcpkit.WithSessionUUID(context.Background(), sessUUID), req))
		require.False(t, m["success"].(bool), reason)
		assert.Equal(t, mcpkit.ErrInvalidArgument, m["error"].(map[string]interface{})["code"], reason)
	}
}

func TestResetRemediation_should_RejectWrongRole(t *testing.T) {
	storage := mcptest.NewTestBacklogStorage(t)
	itemID, sessUUID := mcptest.SetupReviewSession(t, storage)
	dh := &diagnoseHandlers{storage: storage}
	req := mcptest.MakeToolReq(map[string]interface{}{"item_id": itemID, "stuck_reason": string(domain.StuckReasonBouncing)})

	m := mcptest.ParseResult(t, mustCall(t, dh.resetRemediation, mcpkit.WithSessionUUID(context.Background(), sessUUID), req))
	require.False(t, m["success"].(bool))
	assert.Equal(t, mcpkit.ErrPermissionDenied, m["error"].(map[string]interface{})["code"])
}

func mustCall(t *testing.T, h func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error), ctx context.Context, req mcpgo.CallToolRequest) *mcpgo.CallToolResult {
	t.Helper()
	res, err := h(ctx, req)
	require.NoError(t, err)
	return res
}
