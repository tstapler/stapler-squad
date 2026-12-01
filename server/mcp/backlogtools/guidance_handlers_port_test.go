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
)

func guidanceHandlersOn(f *mcptest.RecordingGuidanceStore) (*BacklogHandlers, context.Context) {
	return &BacklogHandlers{guidance: f}, mcpkit.WithSessionUUID(context.Background(), "caller-1")
}

func TestCreateGuidanceRequest_should_PassScopeAndQuestionToTheStore_When_Standalone(t *testing.T) {
	t.Parallel()
	f := mcptest.NewRecordingGuidanceStore()
	h, ctx := guidanceHandlersOn(f)

	res, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]any{"scope": "standalone", "question_text": "Ship it?", "question_type": "yes-no"}))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, f.CreateRes.ID, m["id"])
	require.Len(t, f.CreateCalls, 1)
	assert.Equal(t, domain.RequestScopeStandalone, f.CreateCalls[0].Scope)
	assert.Equal(t, "Ship it?", f.CreateCalls[0].QuestionText)
	assert.Equal(t, domain.QuestionTypeYesNo, f.CreateCalls[0].QuestionType)
	assert.Empty(t, f.CreateCalls[0].SessionUUID, "standalone carries no session")
	assert.Empty(t, f.MirroredReqs)
}

func TestCreateGuidanceRequest_should_ScopeToTheCaller_When_SessionScope(t *testing.T) {
	t.Parallel()
	f := mcptest.NewRecordingGuidanceStore()
	h, ctx := guidanceHandlersOn(f)

	res, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]any{"scope": "session", "question_text": "Which?", "question_type": "short-answer"}))
	require.NoError(t, err)
	require.True(t, mcptest.ParseResult(t, res)["success"].(bool))
	require.Len(t, f.CreateCalls, 1)
	assert.Equal(t, "caller-1", f.CreateCalls[0].SessionUUID)
}

func TestCreateGuidanceRequest_should_MapStoreErrors_When_CreateFails(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		err      error
		wantCode string
		wantMsg  string
	}{
		{"cap exceeded", domain.ErrPendingCapExceeded, mcpkit.ErrPendingCapExceeded, domain.ErrPendingCapExceeded.Error()},
		{"other", errors.New("disk full"), mcpkit.ErrInternalError, "create guidance request: disk full"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := mcptest.NewRecordingGuidanceStore()
			f.CreateErr = tt.err
			h, ctx := guidanceHandlersOn(f)
			res, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]any{"scope": "standalone", "question_text": "Q?", "question_type": "yes-no"}))
			require.NoError(t, err)
			m := mcptest.ParseResult(t, res)
			assert.Equal(t, tt.wantCode, mcptest.ResultCode(m))
			assert.Contains(t, mcptest.ResultErrField(m, "message"), tt.wantMsg)
		})
	}
}

func TestCreateGuidanceRequest_should_UseTheMirroredWriteWithItsCap_When_QuestionsGiven(t *testing.T) {
	t.Parallel()
	f := mcptest.NewRecordingGuidanceStore()
	h, ctx := guidanceHandlersOn(f)
	args := map[string]any{
		"scope": "standalone",
		"questions": []any{map[string]any{
			"text":    "Region?",
			"options": []any{map[string]any{"label": "us"}, map[string]any{"label": "eu"}},
		}},
	}

	res, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(args))
	require.NoError(t, err)

	m := mcptest.ParseResult(t, res)
	require.True(t, m["success"].(bool), "%v", m)
	assert.Equal(t, f.MirroredRes.ID, m["id"])
	require.Len(t, f.MirroredReqs, 1)
	assert.Empty(t, f.CreateCalls, "structured questions go through the mirrored write only")
	assert.Equal(t, "Region?", f.MirroredReqs[0].Params().QuestionText)
	assert.Equal(t, 0, f.MirroredCaps[0], "no cap is set by the tool; 0 selects the default")
}

func TestCreateGuidanceRequest_should_MapStoreErrors_When_MirroredCreateFails(t *testing.T) {
	t.Parallel()
	f := mcptest.NewRecordingGuidanceStore()
	f.MirroredErr = domain.ErrPendingCapExceeded
	h, ctx := guidanceHandlersOn(f)
	res, err := h.createGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]any{
		"scope":     "standalone",
		"questions": []any{map[string]any{"text": "Region?", "options": []any{map[string]any{"label": "us"}, map[string]any{"label": "eu"}}}},
	}))
	require.NoError(t, err)
	assert.Equal(t, mcpkit.ErrPendingCapExceeded, mcptest.ResultCode(mcptest.ParseResult(t, res)))
}

func TestGetGuidanceRequest_should_ReadTheParsedIDAndMapErrors(t *testing.T) {
	t.Parallel()
	id := uuid.New()
	tests := []struct {
		name     string
		err      error
		wantCode string
	}{
		{"ok", nil, ""},
		{"not found", domain.ErrNotFound, mcpkit.ErrItemNotFound},
		{"other", errors.New("boom"), mcpkit.ErrInternalError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := mcptest.NewRecordingGuidanceStore()
			f.GetRes = &domain.GuidanceRequestData{ID: id.String(), Scope: domain.RequestScopeStandalone, QuestionText: "Q?", QuestionType: domain.QuestionTypeYesNo}
			f.GetErr = tt.err
			h, ctx := guidanceHandlersOn(f)
			res, err := h.getGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]any{"question_id": id.String()}))
			require.NoError(t, err)
			m := mcptest.ParseResult(t, res)
			assert.Equal(t, []uuid.UUID{id}, f.GetCalls)
			if tt.wantCode == "" {
				require.True(t, m["success"].(bool), "%v", m)
				assert.Equal(t, id.String(), m["id"])
				return
			}
			assert.Equal(t, tt.wantCode, mcptest.ResultCode(m))
		})
	}
}
