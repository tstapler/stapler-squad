package questionkit

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/session/domain"
)

// answerRecorder is the slice of guidance storage a delivery track writes to.
type answerRecorder struct {
	answers []string
}

func (r *answerRecorder) GetGuidanceRequest(_ context.Context, id uuid.UUID) (*domain.GuidanceRequestData, error) {
	return &domain.GuidanceRequestData{ID: id.String()}, nil
}

func (r *answerRecorder) AnswerGuidanceRequest(_ context.Context, _ uuid.UUID, answer string) (bool, error) {
	r.answers = append(r.answers, answer)
	return true, nil
}

func (r *answerRecorder) SetGuidanceDelivery(context.Context, uuid.UUID, domain.DeliveryRoute, domain.DeliveryState, int) (bool, error) {
	return true, nil
}

// The mirrored row's labels were redacted; the stored answer must be too.
func TestDeliveryTrackFinish_should_StoreARedactedAnswer(t *testing.T) {
	t.Parallel()
	rows := &answerRecorder{}
	track := BeginDelivery(context.Background(), rows, nil, uuid.NewString())
	require.True(t, track.on)

	track.Finish(context.Background(), Applied(), nil, SentDelivery{Route: domain.DeliveryRouteLiveKeystroke}, "use ghp_abcdefghijklmnopqrstuvwxyz0123456789")

	require.Len(t, rows.answers, 1)
	assert.NotContains(t, rows.answers[0], "ghp_abcdefghijklmnopqrstuvwxyz0123456789")
	assert.Contains(t, rows.answers[0], "use ")
}
