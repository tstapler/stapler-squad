package guidancestore

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

func TestGuidanceRequestToData_should_CarryAskColumns_When_RowIsRead(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	ctx := context.Background()
	row, err := repo.client.GuidanceRequest.Create().
		SetScope(string(domain.RequestScopeStandalone)).SetQuestionText("t").
		SetQuestionType(string(domain.QuestionTypeShortAnswer)).
		SetAskVersion(domain.AskSpecVersion).SetAskSpecJSON("spec").SetAskSpecHash("hash").
		SetAskAnswersJSON("answers").SetAskEffectsJSON("effects").SetContextJSON("ctx").
		Save(ctx)
	require.NoError(t, err)

	got, err := repo.GetGuidanceRequest(ctx, row.ID)
	require.NoError(t, err)
	assert.Equal(t, []any{domain.AskSpecVersion, "spec", "hash", "answers", "effects", "ctx"},
		[]any{got.AskVersion, got.AskSpecJSON, got.AskSpecHash, got.AskAnswersJSON, got.AskEffectsJSON, got.ContextJSON})
}

func TestCreateGuidanceRequest_should_DefaultToLegacyAskVersion_When_NotABatchedAsk(t *testing.T) {
	t.Parallel()
	got, err := newTestRepo(t).CreateGuidanceRequest(context.Background(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeStandalone, QuestionText: "q", QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)
	assert.Zero(t, got.AskVersion)
}
