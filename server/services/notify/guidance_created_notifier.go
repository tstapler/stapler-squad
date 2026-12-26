package notify

import (
	"context"
	"net/url"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/domain"
)

const maxGuidanceNotificationLen = 500

// slackSend delivers one question to Slack; path is the dashboard path that opens it.
type slackSend func(ctx context.Context, title, question, path string)

// NewGuidanceCreatedNotifier announces a new request to the owner: a notification on
// bus (web inbox and push) and a Slack message when a webhook is configured. slack may
// be nil. The priority is urgent because push drops anything lower.
func NewGuidanceCreatedNotifier(bus *events.EventBus, slack *SlackNotifier, loadCfg func() *config.Config, dashboardBaseURL func() string) func(context.Context, *domain.GuidanceRequestData) {
	var send slackSend
	if slack != nil {
		send = func(ctx context.Context, title, question, path string) {
			cfg := loadCfg()
			base := cfg.Slack.DashboardBaseURL
			if base == "" {
				base = dashboardBaseURL()
			}
			slack.NotifyGuidanceRequest(ctx, cfg, title, question, base, path)
		}
	}
	return guidanceCreatedNotifier(bus, send)
}

func guidanceCreatedNotifier(bus *events.EventBus, slack slackSend) func(context.Context, *domain.GuidanceRequestData) {
	return func(ctx context.Context, d *domain.GuidanceRequestData) {
		title := "Question waiting for your answer"
		question, ownerAction := strings.CutPrefix(d.QuestionText, domain.OwnerActionQuestionPrefix)
		if ownerAction {
			title = "Owner action requested"
		}
		question, _ = secretscan.RedactSecrets(question) // it leaves the machine

		meta := map[string]string{"guidance_request_id": d.ID}
		subject, path := d.AskerSessionUUID, "/"
		if subject == "" {
			subject = d.SessionUUID
		}
		if subject != "" {
			path = "/?session=" + url.QueryEscape(subject)
		} else {
			subject = d.ID
		}
		if d.ItemID != nil {
			subject = d.ItemID.String()
			meta["item_id"] = subject
			path = "/backlog?item=" + url.QueryEscape(subject)
		}
		bus.Publish(events.NewNotificationEvent(
			subject, "", "guidance-"+d.ID,
			int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED),
			int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_URGENT),
			title, TruncateString(question, maxGuidanceNotificationLen),
			meta,
		))
		if slack != nil {
			slack(ctx, title, question, path)
		}
	}
}
