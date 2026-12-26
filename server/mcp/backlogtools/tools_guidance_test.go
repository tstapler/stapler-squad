package backlogtools

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/server/mcp/mcpkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// --- create_guidance_request: one happy path per question kind ---

func TestCreateGuidanceRequest_should_CreatePendingRequest_When_QuestionTypeYesNo(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	callerUUID := uuid.New().String()
	ctx := mcpkit.WithSessionUUID(context.Background(), callerUUID)

	result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "standalone",
		"question_text": "Deploy to prod now?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "expected success, got: %v", m)
	assert.Equal(t, "standalone", m["scope"])
	assert.Equal(t, "yes-no", m["question_type"])
	assert.Equal(t, "pending", m["status"])
	assert.NotEmpty(t, m["id"])
}

func TestCreateGuidanceRequest_should_CreatePendingRequest_When_QuestionTypeMultipleChoice(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	callerUUID := uuid.New().String()
	ctx := mcpkit.WithSessionUUID(context.Background(), callerUUID)

	result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "standalone",
		"question_text": "Which approach?",
		"question_type": "multiple-choice",
		"options":       []interface{}{"approach A", "approach B"},
	}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "expected success, got: %v", m)
	assert.Equal(t, "multiple-choice", m["question_type"])
	opts, ok := m["options"].([]interface{})
	require.True(t, ok, "expected options to be present in the result")
	assert.Equal(t, []interface{}{"approach A", "approach B"}, opts)
}

func TestCreateGuidanceRequest_should_CreatePendingRequest_When_QuestionTypeShortAnswer(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	callerUUID := uuid.New().String()
	ctx := mcpkit.WithSessionUUID(context.Background(), callerUUID)

	result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "session",
		"question_text": "What should the migration name be?",
		"question_type": "short-answer",
	}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "expected success, got: %v", m)
	assert.Equal(t, "session", m["scope"])
	assert.Equal(t, "short-answer", m["question_type"])
	// scope=session fills in.SessionUUID from the caller, per
	// applyGuidanceRequestScopeFields.
	assert.Equal(t, callerUUID, m["session_uuid"])
}

// --- create_guidance_request: malformed/unparseable options ---

// TestParseGuidanceOptionsArg_should_ReturnEmpty_When_OptionsArgIsNotAnArray
// covers parseGuidanceOptionsArg directly for the shapes the MCP framework
// can hand it that aren't the expected []any of strings: a bare string, an
// array of non-string elements, and an empty array.
func TestParseGuidanceOptionsArg_should_ReturnEmpty_When_OptionsArgIsNotAnArray(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args map[string]any
	}{
		{"options is a bare string, not an array", map[string]any{"options": "not-an-array"}},
		{"options array contains only non-string elements", map[string]any{"options": []any{1, 2, 3}}},
		{"options is an empty array", map[string]any{"options": []any{}}},
		{"options key absent", map[string]any{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, "", parseGuidanceOptionsArg(tt.args))
		})
	}
}

// TestCreateGuidanceRequest_should_SucceedWithNoOptions_When_OptionsArgIsUnparseable
// confirms create_guidance_request degrades gracefully (creates the request
// with empty options) rather than erroring when "options" is present but not
// the expected array-of-strings shape.
func TestCreateGuidanceRequest_should_SucceedWithNoOptions_When_OptionsArgIsUnparseable(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	callerUUID := uuid.New().String()
	ctx := mcpkit.WithSessionUUID(context.Background(), callerUUID)

	result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "standalone",
		"question_text": "Which approach?",
		"question_type": "multiple-choice",
		"options":       "not-an-array",
	}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "expected success even with an unparseable options arg, got: %v", m)
	_, hasOptions := m["options"]
	assert.False(t, hasOptions, "options must be omitted (empty), not error, for an unparseable options arg")
}

// --- create_guidance_request: validation errors ---

func TestCreateGuidanceRequest_should_ReturnError_When_ScopeInvalid(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), uuid.New().String())

	result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "not-a-real-scope",
		"question_text": "Deploy?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

func TestCreateGuidanceRequest_should_ReturnError_When_NoCallerSessionUUID(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}

	result, err := h.createGuidanceRequest(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "standalone",
		"question_text": "Deploy?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// --- create_guidance_request: scope=backlog-item ownership (AC6) ---

func TestCreateGuidanceRequest_should_Succeed_When_BacklogItemScopeCallerIsLinked(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "guidance mcp test item"})
	require.NoError(t, err)
	callerUUID := uuid.New().String()
	_, err = storage.CreateItemSession(ctx, backlogdto.ItemSessionData{
		ItemID:      item.ID,
		SessionUUID: callerUUID,
		SessionRole: "work",
	})
	require.NoError(t, err)

	result, err := h.createGuidanceRequest(mcpkit.WithSessionUUID(ctx, callerUUID), mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "backlog-item",
		"item_id":       item.ID,
		"question_text": "Merge now?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "expected success, got: %v", m)
	assert.Equal(t, item.ID, m["item_id"])
}

func TestCreateGuidanceRequest_should_ReturnPermissionDenied_When_BacklogItemScopeCallerNotLinked(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	ctx := context.Background()

	item, err := storage.CreateBacklogItem(ctx, backlogdto.BacklogItemData{Title: "guidance mcp unlinked item"})
	require.NoError(t, err)
	callerUUID := uuid.New().String()

	result, err := h.createGuidanceRequest(mcpkit.WithSessionUUID(ctx, callerUUID), mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "backlog-item",
		"item_id":       item.ID,
		"question_text": "Merge now?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	require.False(t, m["success"].(bool))
	errMap, ok := m["error"].(map[string]interface{})
	require.True(t, ok)
	assert.Equal(t, mcpkit.ErrPermissionDenied, errMap["code"])
}

// --- get_guidance_request: round trip through create/get ---

func TestGetGuidanceRequest_should_RoundTrip_When_RequestWasJustCreated(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	ctx := mcpkit.WithSessionUUID(context.Background(), uuid.New().String())

	created, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{
		"scope":         "standalone",
		"question_text": "Round trip question?",
		"question_type": "yes-no",
	}))
	require.NoError(t, err)
	createdM := mcptest.ParseResult(t, created)
	require.True(t, createdM["success"].(bool))
	id, ok := createdM["id"].(string)
	require.True(t, ok)
	require.NotEmpty(t, id)

	fetched, err := h.getGuidanceRequest(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"question_id": id,
	}))
	require.NoError(t, err)
	fetchedM := mcptest.ParseResult(t, fetched)
	require.True(t, fetchedM["success"].(bool), "expected success, got: %v", fetchedM)
	assert.Equal(t, id, fetchedM["id"])
	assert.Equal(t, "Round trip question?", fetchedM["question_text"])
	assert.Equal(t, "pending", fetchedM["status"])
}

func TestGetGuidanceRequest_should_ReturnError_When_IdNotFound(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}

	result, err := h.getGuidanceRequest(context.Background(), mcptest.MakeToolReq(map[string]interface{}{
		"question_id": uuid.New().String(),
	}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

func TestGetGuidanceRequest_should_ReturnError_When_QuestionIdMissing(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}

	result, err := h.getGuidanceRequest(context.Background(), mcptest.MakeToolReq(map[string]interface{}{}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)
	assert.False(t, m["success"].(bool))
}

// A stopped or archived session's answer is stored, not pushed (ADR-005 resume
// route); the agent reads it back after the operator resumes the session.
func TestGetGuidanceRequest_should_ReturnTheStoredAnswer_When_AnswerWasSavedForALaterResume(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage}
	sessionUUID := uuid.New().String()
	created, err := h.createGuidanceRequest(mcpkit.WithSessionUUID(context.Background(), sessionUUID), mcptest.MakeToolReq(map[string]interface{}{
		"scope": "session", "question_text": "Which cache?", "question_type": "multiple-choice",
		"options": []interface{}{"Redis", "Memcached"},
	}))
	require.NoError(t, err)
	id := mcptest.ParseResult(t, created)["id"].(string)
	rowID := uuid.MustParse(id)

	applied, err := storage.AnswerGuidanceRequest(context.Background(), rowID, "Redis")
	require.NoError(t, err)
	require.True(t, applied)
	_, err = storage.SetGuidanceDelivery(context.Background(), rowID, domain.DeliveryRouteResume, domain.DeliveryStateSavedForLater, 0)
	require.NoError(t, err)

	fetched, err := h.getGuidanceRequest(mcpkit.WithSessionUUID(context.Background(), sessionUUID), mcptest.MakeToolReq(map[string]interface{}{"question_id": id}))

	require.NoError(t, err)
	m := mcptest.ParseResult(t, fetched)
	require.True(t, m["success"].(bool), "got: %v", m)
	assert.Equal(t, "answered", m["status"])
	assert.Equal(t, "Redis", m["answer"])
	assert.Equal(t, "saved_for_later", m["delivery_state"])
	assert.NotEmpty(t, m["answered_at"])
}

func TestCreateGuidanceRequest_should_RecordAskerAndArmWake_ForEveryScopeAndShape(t *testing.T) {
	t.Parallel()
	structured := []interface{}{map[string]interface{}{
		"text": "Which?", "options": []interface{}{map[string]interface{}{"label": "a"}, map[string]interface{}{"label": "b"}},
	}}
	tests := map[string]map[string]interface{}{
		"standalone": {"scope": "standalone", "question_text": "Q?", "question_type": "yes-no"},
		"session":    {"scope": "session", "question_text": "Q?", "question_type": "yes-no"},
		"structured": {"scope": "standalone", "questions": structured},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage := mcptest.NewTestBacklogStorage(t)
			callerUUID := uuid.New().String()
			var armed []string
			h := &backlogHandlers{storage: storage, guidance: storage, armAnswerWake: func(_ context.Context, asker, id string) error {
				armed = append(armed, asker, id)
				return nil
			}}

			result, err := h.createGuidanceRequest(verifiedCtx(callerUUID), mcptest.MakeToolReq(args))
			require.NoError(t, err)

			m := mcptest.ParseResult(t, result)
			require.True(t, m["success"].(bool), "%v", m)
			assert.Equal(t, true, m["wake_on_answer"])
			row, err := storage.GetGuidanceRequest(context.Background(), uuid.MustParse(m["id"].(string)))
			require.NoError(t, err)
			assert.Equal(t, callerUUID, row.AskerSessionUUID)
			assert.Equal(t, []string{callerUUID, row.ID}, armed)
		})
	}
}

func TestCreateGuidanceRequest_should_KeepTheRequestAndSayWhy_When_WakeCannotBeArmed(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage, armAnswerWake: func(context.Context, string, string) error {
		return errors.New("wakes are turned off")
	}}

	result, err := h.createGuidanceRequest(verifiedCtx(uuid.New().String()),
		mcptest.MakeToolReq(map[string]interface{}{"scope": "standalone", "question_text": "Q?", "question_type": "yes-no"}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, "wakes are turned off", m["wake_unavailable"])
	assert.Nil(t, m["wake_on_answer"])
}

func verifiedCtx(id string) context.Context {
	return mcpkit.WithVerifiedSessionUUID(mcpkit.WithSessionUUID(context.Background(), id), id)
}

func TestCreateGuidanceRequest_should_NotArmAWake_When_CallerIsUnverified(t *testing.T) {
	t.Parallel()
	storage := mcptest.NewTestBacklogStorage(t)
	h := &backlogHandlers{storage: storage, guidance: storage, armAnswerWake: func(context.Context, string, string) error {
		t.Error("armed a wake for a claimed, unproven session")
		return nil
	}}

	result, err := h.createGuidanceRequest(mcpkit.WithSessionUUID(context.Background(), uuid.New().String()),
		mcptest.MakeToolReq(map[string]interface{}{"scope": "standalone", "question_text": "Q?", "question_type": "yes-no"}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, result)
	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, mcpkit.IdentityUnverifiedMessage, m["wake_unavailable"])
	assert.Nil(t, m["wake_on_answer"])
}

// A respawned session re-asking must not add a second row (and second page), and
// is the one to be woken; a claimed identity must not take the row over.
func TestCreateGuidanceRequest_should_ReuseTheOpenRow_When_AnotherSessionReasks(t *testing.T) {
	t.Parallel()
	structured := []interface{}{map[string]interface{}{
		"text": "Which?", "options": []interface{}{map[string]interface{}{"label": "a"}, map[string]interface{}{"label": "b"}},
	}}
	for name, args := range map[string]map[string]interface{}{
		"plain":      {"scope": "standalone", "question_text": "Q?", "question_type": "yes-no"},
		"structured": {"scope": "standalone", "questions": structured},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			storage := mcptest.NewTestBacklogStorage(t)
			var armed []string
			h := &backlogHandlers{storage: storage, guidance: storage, armAnswerWake: func(_ context.Context, asker, _ string) error {
				armed = append(armed, asker)
				return nil
			}}
			first, respawned, forger := uuid.NewString(), uuid.NewString(), uuid.NewString()
			ask := func(ctx context.Context) string {
				result, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(args))
				require.NoError(t, err)
				m := mcptest.ParseResult(t, result)
				require.True(t, m["success"].(bool), "%v", m)
				return m["id"].(string)
			}

			id := ask(verifiedCtx(first))
			assert.Equal(t, id, ask(verifiedCtx(respawned)))
			assert.Equal(t, id, ask(mcpkit.WithSessionUUID(context.Background(), forger)))

			row, err := storage.GetGuidanceRequest(context.Background(), uuid.MustParse(id))
			require.NoError(t, err)
			assert.Equal(t, respawned, row.AskerSessionUUID)
			assert.Equal(t, []string{first, respawned}, armed)
		})
	}
}
