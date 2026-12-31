package notify

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/tstapler/stapler-squad/config"
	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/events"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/server/services/secretscan"
	"github.com/tstapler/stapler-squad/session/domain"
)

const (
	maxGuidanceNotificationLen = 500
	// Per-line limits of a batched ask: 8 prompts must all stay visible, and
	// the whole push payload must stay well under the 4 KiB web-push limit.
	maxAskNoticeTitleLen  = 100
	maxAskNoticePromptLen = 80
)

// MetaAskID is the notification metadata key of a batched ask's request id.
const MetaAskID = "ask_id"

// slackSend delivers one request to Slack; path is the dashboard path that opens it.
type slackSend func(ctx context.Context, title string, lines []string, path string)

// NewGuidanceCreatedNotifier announces a new request to the owner: a notification on
// bus (web inbox and push) and a Slack message when a webhook is configured. slack may
// be nil. The priority is urgent because push drops anything lower.
func NewGuidanceCreatedNotifier(bus *events.EventBus, slack *SlackNotifier, loadCfg func() *config.Config, dashboardBaseURL func() string) func(context.Context, *domain.GuidanceRequestData) {
	var send slackSend
	if slack != nil {
		send = func(ctx context.Context, title string, lines []string, path string) {
			cfg := loadCfg()
			base := cfg.Slack.DashboardBaseURL
			if base == "" {
				base = dashboardBaseURL()
			}
			slack.notifyGuidance(ctx, cfg, title, lines, base, path)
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
		question = secretscan.RedactForModel(question) // it leaves the machine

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
		message := TruncateString(question, maxGuidanceNotificationLen)
		lines := []string{question}
		if d.AskVersion > 0 {
			title, lines = askNotice(d)
			message = strings.Join(lines, "\n")
			meta[MetaAskID] = d.ID
			path = "/review-queue?ask=" + url.QueryEscape(d.ID)
		}
		bus.Publish(events.NewNotificationEvent(
			subject, "", "guidance-"+d.ID,
			int32(sessionv1.NotificationType_NOTIFICATION_TYPE_INPUT_REQUIRED),
			int32(sessionv1.NotificationPriority_NOTIFICATION_PRIORITY_URGENT),
			title, message,
			meta,
		))
		if slack != nil {
			slack(ctx, title, lines, path)
		}
	}
}

// askNotice is the headline and body of a batched ask, built from its typed spec:
// the ask's title, then one numbered line per prompt. Every agent-written string
// is redacted before it is truncated, so a cut cannot hide part of a secret.
func askNotice(d *domain.GuidanceRequestData) (headline string, lines []string) {
	line := func(s string, maxRunes int) string {
		s = questionkit.SanitizeNotificationText(secretscan.RedactForModel(s))
		return TruncateString(s, maxRunes)
	}
	spec, err := domain.ParseStoredAskSpec(d.AskSpecJSON, "")
	if err != nil {
		log.Warn("[GuidanceNotifier] unreadable ask spec; announcing the title only", "id", d.ID, "err", err)
		return "Questions waiting for your answer", []string{line(d.QuestionText, maxAskNoticeTitleLen)}
	}
	headline = fmt.Sprintf("%d questions waiting for your answer", len(spec.Questions))
	if len(spec.Questions) == 1 {
		headline = "1 question waiting for your answer"
	}
	lines = []string{line(spec.Title, maxAskNoticeTitleLen)}
	for i, q := range spec.Questions {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, line(q.Prompt, maxAskNoticePromptLen)))
	}
	return headline, lines
}
