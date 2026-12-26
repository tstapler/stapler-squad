package notify

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/session/domain"
)

func TestGuidanceCreatedNotifier_should_PublishUrgentNotificationAndSendSlack(t *testing.T) {
	t.Parallel()
	itemID := uuid.New()
	tests := []struct {
		name        string
		row         domain.GuidanceRequestData
		wantSubject string
		wantPath    string
		wantTitle   string
	}{
		{"backlog item", domain.GuidanceRequestData{ID: "r1", ItemID: &itemID, AskerSessionUUID: "s1", QuestionText: "Q?"},
			itemID.String(), "/backlog?item=" + itemID.String(), "Question waiting for your answer"},
		{"session", domain.GuidanceRequestData{ID: "r2", SessionUUID: "s2", QuestionText: "Q?"},
			"s2", "/?session=s2", "Question waiting for your answer"},
		{"owner action", domain.GuidanceRequestData{ID: "r3", ItemID: &itemID, QuestionText: domain.OwnerActionQuestionPrefix + "Q?"},
			itemID.String(), "/backlog?item=" + itemID.String(), "Owner action requested"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			bus := events.NewEventBus(4)
			ch, _ := bus.Subscribe(ctx)
			var slackTitle, slackQuestion, slackPath string

			guidanceCreatedNotifier(bus, func(_ context.Context, title, question, path string) {
				slackTitle, slackQuestion, slackPath = title, question, path
			})(ctx, &tt.row)

			require.Len(t, ch, 1)
			ev := <-ch
			assert.Equal(t, tt.wantSubject, ev.SessionID)
			assert.Equal(t, tt.wantTitle, ev.NotificationTitle)
			assert.Equal(t, "Q?", ev.NotificationMessage)
			assert.Equal(t, int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED), ev.NotificationType)
			assert.Equal(t, int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_URGENT), ev.NotificationPriority)
			assert.Equal(t, tt.row.ID, ev.NotificationMetadata["guidance_request_id"])
			assert.Equal(t, []string{tt.wantTitle, "Q?", tt.wantPath}, []string{slackTitle, slackQuestion, slackPath})
		})
	}
}
