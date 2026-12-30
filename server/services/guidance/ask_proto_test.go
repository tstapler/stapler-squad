package guidance

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestSubmitAsk_should_ReturnUnimplemented_When_Called(t *testing.T) {
	t.Parallel()
	_, err := (&GuidanceRequestService{}).SubmitAsk(context.Background(), connect.NewRequest(&sessionv1.SubmitAskRequest{}))
	assert.Equal(t, connect.CodeUnimplemented, connect.CodeOf(err))
}

func TestGuidanceRequestToProto_should_CarryAskFields_When_RowIsABatchedAsk(t *testing.T) {
	t.Parallel()
	criterion := 1
	spec, err := domain.NewAskSpec(domain.AskSpec{
		ItemID: "i", Title: "t", Context: domain.AskContext{Markdown: "m"},
		Questions: []domain.AskQuestion{{ID: "w", Kind: domain.AskKindWaiveCriterion, Prompt: "p", Criterion: &criterion}},
	})
	require.NoError(t, err)
	spec, err = spec.WithTargets(map[string]domain.AskTarget{"w": {ItemID: "i", Criterion: &criterion, Hash: "h"}})
	require.NoError(t, err)
	specJSON, contextJSON, err := spec.Encode()
	require.NoError(t, err)

	out := guidanceRequestToProto(&domain.GuidanceRequestData{
		AskVersion: domain.AskSpecVersion, AskSpecJSON: specJSON, ContextJSON: contextJSON,
		AskAnswersJSON: `[{"question_id":"w","choices":["keep"],"comment":"c"}]`,
		AskEffectsJSON: `[{"question_id":"w","status":"refused","reason":"stale"}]`,
	})

	assert.EqualValues(t, domain.AskSpecVersion, out.GetAskVersion())
	assert.Equal(t, "m", out.GetAsk().GetContext().GetMarkdown())
	q := out.GetAsk().GetQuestions()[0]
	assert.EqualValues(t, 1, q.GetCriterion())
	require.Len(t, q.GetChoices(), 3)
	assert.False(t, q.GetChoices()[0].GetPreselectable())
	assert.NotEmpty(t, q.GetChoices()[0].GetEffect())
	assert.Equal(t, "c", out.GetAskAnswers()[0].GetComment())
	assert.Equal(t, "stale", out.GetAskEffects()[0].GetReason())
}

func TestGuidanceRequestToProto_should_LeaveAskEmpty_When_RowIsLegacyOrUnreadable(t *testing.T) {
	t.Parallel()
	assert.Nil(t, guidanceRequestToProto(&domain.GuidanceRequestData{AskSpecJSON: `{}`}).GetAsk())
	bad := guidanceRequestToProto(&domain.GuidanceRequestData{AskVersion: 1, AskSpecJSON: "{", AskAnswersJSON: "{"})
	assert.Nil(t, bad.GetAsk())
	assert.Empty(t, bad.GetAskAnswers())
}
