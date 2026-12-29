package guidancestore_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestSetGuidanceCreatedHook_should_FireOncePerNewAgentRequest(t *testing.T) {
	t.Parallel()
	repo := session.NewTestEntRepository(t)
	ctx := context.Background()
	var got []string
	repo.SetGuidanceCreatedHook(func(_ context.Context, d *domain.GuidanceRequestData) { got = append(got, d.ID) })
	in := domain.CreateGuidanceRequestInput{
		Scope: domain.RequestScopeStandalone, QuestionText: "Ship it?",
		QuestionType: domain.QuestionTypeYesNo, AskerSessionUUID: "asker",
	}

	first, err := repo.CreateGuidanceRequest(ctx, in)
	require.NoError(t, err)
	again, err := repo.CreateGuidanceRequest(ctx, in)
	require.NoError(t, err)
	peer, err := domain.NewGuidanceRequest(domain.GuidanceRequestParams{
		Scope: domain.RequestScopeSession, SessionUUID: "asker", AskerSessionUUID: "asker", Source: domain.QuestionSourcePeer,
		AnswererKind: domain.AnswererKindSession, AnswererSessionUUID: "peer",
		QuestionText: "Help?", QuestionType: domain.QuestionTypeShortAnswer,
	})
	require.NoError(t, err)
	_, err = repo.CreateMirroredGuidanceRequest(ctx, peer, 0)
	require.NoError(t, err)

	assert.Equal(t, first.ID, again.ID)
	assert.Equal(t, []string{first.ID}, got, "not for a repeat ask, nor for a peer request")
}
