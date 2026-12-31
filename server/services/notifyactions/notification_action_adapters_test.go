package notifyactions

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/server/middleware"
	"github.com/tstapler/stapler-squad/server/services/guidance"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestAnswerGuidance_should_ReturnOwnerSignInError_When_OwnerActionAnsweredWithoutSession(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	row, err := storage.CreateGuidanceRequest(t.Context(), domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeSession, SessionUUID: "s", QuestionType: domain.QuestionTypeShortAnswer,
		QuestionText: domain.OwnerActionQuestionPrefix + "merge it?",
	})
	require.NoError(t, err)

	answerer := NewGuidanceAnswerer(guidance.NewGuidanceRequestService(storage, nil, nil))
	_, err = answerer.AnswerGuidance(context.Background(), row.ID, "yes")

	require.Error(t, err)
	assert.True(t, middleware.IsOwnerSignInRequired(err), "the UI offers sign-in only for an error: %v", err)
}
