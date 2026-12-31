package guidance

import (
	"context"
	"testing"
	"time"

	"github.com/tstapler/stapler-squad/server/middleware"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/pkg/events"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
)

// AnswerGuidanceRequest only records: for a hook-mirrored row nothing reaches the
// asking session, which is why the panel offers Open session instead.
func TestAnswerGuidanceRequest_should_DeliverNothing_When_RowIsHookMirrored(t *testing.T) {
	t.Parallel()
	storage := svctest.CreateTestStorage(t)
	bus := events.NewEventBus(10)
	svc := NewGuidanceRequestService(storage, &busNotifier{bus}, nil)
	ctx := context.Background()
	mirror := newRealStoreMirror(storage, questionkit.NewPendingQuestionStore(time.Now), &mirrorCounts{})
	id, ok := mirror.Mirror(mirrorReq(t, "toolu_panel", "Which color?", true))
	require.True(t, ok)
	ch, subID := bus.Subscribe(ctx)
	defer bus.Unsubscribe(subID)

	resp, err := svc.AnswerGuidanceRequest(middleware.ContextWithOwnerSession(ctx), connect.NewRequest(&sessionv1.AnswerGuidanceRequestRequest{Id: id, Answer: "Red"}))

	require.NoError(t, err)
	assert.True(t, resp.Msg.GetApplied(), "the RPC reports success")
	row, err := storage.GetGuidanceRequest(ctx, uuid.MustParse(id))
	require.NoError(t, err)
	assert.Equal(t, "Red", row.Answer)
	assert.Zero(t, row.DeliveryAttempts, "nothing was typed into the pane")
	assert.NotEqual(t, domain.DeliveryStateSent, row.DeliveryState)
	assert.NotEqual(t, domain.DeliveryRouteHookReply, row.DeliveryRoute, "no hook will serve this answer")
	select {
	case ev := <-ch:
		t.Fatalf("no notification expected for a hook row, got %+v", ev)
	default:
	}
}
