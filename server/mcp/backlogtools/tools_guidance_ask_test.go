package backlogtools

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/mcp/internal/mcptest"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestGetGuidanceRequest_should_ReturnTypedAnswersAndEffects_When_AskIsBatched(t *testing.T) {
	t.Parallel()
	h, storage, ctx := newGuidanceCaller(t)
	spec, err := domain.NewAskSpec(domain.AskSpec{Title: "Release", Questions: []domain.AskQuestion{
		{ID: "db", Kind: domain.AskKindText, Prompt: "Which database?"},
	}})
	require.NoError(t, err)
	created, _, err := storage.CreateAsk(context.Background(), domain.CreateAskInput{Spec: spec, SessionUUID: uuid.NewString()})
	require.NoError(t, err)
	id := uuid.MustParse(created.ID)
	applied, err := storage.AnswerAsk(context.Background(), id,
		[]domain.AskAnswer{{QuestionID: "db", Text: "sqlite", Comment: "for now"}},
		[]domain.AskEffectResult{{QuestionID: "db", Status: domain.AskEffectNone}}, "Release: answered")
	require.NoError(t, err)
	require.True(t, applied)

	result, err := h.getGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{"question_id": created.ID}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)

	require.True(t, m["success"].(bool), "got: %v", m)
	assert.Equal(t, "Which database?", m["ask_questions"].([]interface{})[0].(map[string]interface{})["prompt"])
	answer := m["ask_answers"].([]interface{})[0].(map[string]interface{})
	assert.Equal(t, "sqlite", answer["text"])
	assert.Equal(t, "for now", answer["comment"])
	assert.Equal(t, "none", m["ask_effects"].([]interface{})[0].(map[string]interface{})["status"])
}

func TestGetGuidanceRequest_should_OmitAskFields_When_RowIsSingleQuestion(t *testing.T) {
	t.Parallel()
	h, storage, ctx := newGuidanceCaller(t)
	row, err := storage.CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeStandalone, QuestionText: "Proceed?", QuestionType: domain.QuestionTypeYesNo,
	})
	require.NoError(t, err)

	result, err := h.getGuidanceRequest(ctx, mcptest.MakeToolReq(map[string]interface{}{"question_id": row.ID}))
	require.NoError(t, err)
	m := mcptest.ParseResult(t, result)

	assert.Equal(t, "Proceed?", m["question_text"])
	assert.NotContains(t, m, "ask_questions")
}
