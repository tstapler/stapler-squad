package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/server/services/approvalkit"
	"github.com/tstapler/stapler-squad/server/services/questionkit"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/queue"
)

// maxSlackBlockTextLen caps a single Slack Block Kit text block at 2900 runes,
// leaving headroom under Slack's hard 3000-character-per-block limit (mirrors
// MaxNotificationMessageLen and maxEscalationReasonLen).
const maxSlackBlockTextLen = 2900

// slackDispatchTimeout bounds each asynchronously-dispatched Slack send. It is
// intentionally short — Slack notifications are best-effort and must never
// become a source of goroutine buildup during an extended outage.
const slackDispatchTimeout = 5 * time.Second

// maxSlackErrorBodyLen bounds how much of a non-2xx response body postToSlack
// reads into its returned error (Slack's own error bodies are short
// plain-text tokens like "no_service"; the cap guards against an oversized
// body from a misbehaving user-supplied webhook URL).
const maxSlackErrorBodyLen = 256

// SlackNotifier formats Block Kit messages and delivers them to a configured
// Slack Incoming Webhook. It is the single implementation of this concern in
// the codebase (no interface — see the `interface-pollution-checklist` skill).
// All Notify*/MaybeNotify* methods are non-blocking: they dispatch the actual
// HTTP POST on an internal goroutine (dispatchAsync) and return immediately.
type SlackNotifier struct {
	httpClient *http.Client

	mu                  sync.Mutex
	thresholdCrossed    bool
	lastDeliveryAt      time.Time
	lastDeliverySuccess bool
	lastDeliveryError   string
	lastDeliveryAttempt bool
}

// NewSlackNotifier constructs a SlackNotifier with a 5-second-timeout HTTP
// client, mirroring domainage/domain_checker.go's http.Client{Timeout: 3 * time.Second}
// shape.
func NewSlackNotifier() *SlackNotifier {
	return &SlackNotifier{
		httpClient: &http.Client{Timeout: 5 * time.Second},
	}
}

// resolveSlackWebhookURL returns the effective Slack webhook URL: the
// SLACK_WEBHOOK_URL env override if set, else the decrypted stored
// ciphertext, else "" with no error (the "not configured" clean no-op case).
// Mirrors backlog_service_lifecycle.go:67-71's exact
// cfg.GetOrCreateEncryptionKey() -> session.DecryptToken(...) call shape.
func resolveSlackWebhookURL(cfg *config.Config) (string, error) {
	if v := cfg.SlackWebhookURLOverride(); v != "" {
		return v, nil
	}
	if cfg.Slack.WebhookURLEncrypted == "" {
		return "", nil
	}
	key, err := cfg.GetOrCreateEncryptionKey()
	if err != nil {
		return "", fmt.Errorf("resolve slack webhook url: %w", err)
	}
	return domain.DecryptToken(key, cfg.Slack.WebhookURLEncrypted)
}

// resolveSlackSigningSecret returns the effective Slack app signing secret,
// same precedence/shape as resolveSlackWebhookURL.
func resolveSlackSigningSecret(cfg *config.Config) (string, error) {
	if v := cfg.SlackSigningSecretOverride(); v != "" {
		return v, nil
	}
	if cfg.Slack.SigningSecretEncrypted == "" {
		return "", nil
	}
	key, err := cfg.GetOrCreateEncryptionKey()
	if err != nil {
		return "", fmt.Errorf("resolve slack signing secret: %w", err)
	}
	return domain.DecryptToken(key, cfg.Slack.SigningSecretEncrypted)
}

// slackWebhookPayload is a Slack Incoming Webhook Block Kit message body.
type slackWebhookPayload struct {
	Text   string       `json:"text"`
	Blocks []slackBlock `json:"blocks,omitempty"`
}

// slackBlock is a single Block Kit block: "section" (Text set) for message
// body blocks, or "actions" (Elements set) for the Phase 2 Approve/Deny
// button row — one struct so slackWebhookPayload.Blocks stays homogeneous.
type slackBlock struct {
	Type     string               `json:"type"`
	Text     *slackBlockText      `json:"text,omitempty"`
	Elements []slackButtonElement `json:"elements,omitempty"`
}

// slackBlockText is a Block Kit text object.
type slackBlockText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// slackButtonElement is a Block Kit button element. Value carries
// "<approvalID>:allow" or "<approvalID>:deny", which
// SlackInteractiveHandler.Handle (slack_interactive_handler.go) splits back
// apart to resolve the approval.
type slackButtonElement struct {
	Type     string          `json:"type"`
	Text     *slackBlockText `json:"text"`
	Value    string          `json:"value"`
	ActionID string          `json:"action_id"`
	Style    string          `json:"style,omitempty"`
}

// escapeSlackMrkdwn escapes Slack's three mrkdwn special chars in
// dynamic/agent-influenced text before it enters a Block Kit text object,
// preventing injected directives like "<!channel>". "&" must be escaped
// first, or escaping "<"/">" afterward double-escapes it.
func escapeSlackMrkdwn(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// truncateForSlackBlock caps s at maxRunes runes (rune-safe), appending
// "... truncated, see dashboard" when truncation occurs. Same shape as
// TruncateString (notification_text.go) but with a dashboard-pointing
// suffix instead of a bare "...".
func truncateForSlackBlock(s string, maxRunes int) string {
	const suffix = "... truncated, see dashboard"
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	// Leave room for the suffix itself so the total stays within maxRunes.
	suffixLen := len([]rune(suffix))
	cut := maxRunes - suffixLen
	if cut < 0 {
		cut = 0
	}
	return string(r[:cut]) + suffix
}

// postToSlack marshals payload and POSTs it to webhookURL. It never lets the
// raw *url.Error from httpClient.Do (which embeds the full request URL)
// reach a log call or returned error — both transport and non-2xx failures
// return a fresh, sanitized error instead. Updates the delivery-status
// fields under n.mu on every call.
func (n *SlackNotifier) postToSlack(ctx context.Context, webhookURL string, payload slackWebhookPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		n.recordDelivery(false, "failed to marshal slack payload")
		return fmt.Errorf("marshal slack payload: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhookURL, bytes.NewReader(body))
	if err != nil {
		n.recordDelivery(false, "failed to build slack request")
		return errors.New("slack webhook request failed: invalid request")
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.httpClient.Do(req)
	if err != nil {
		// Deliberately do not wrap err: http.Client.Do failures are *url.Error,
		// whose Error() string embeds the full request URL (the webhook
		// credential). Construct a fresh, unwrapped error instead.
		sanitized := errors.New("slack webhook request failed: network error")
		n.recordDelivery(false, sanitized.Error())
		log.Warn("SlackNotifier: send failed", "error", sanitized)
		return sanitized
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Slack's own error responses are a short plain-text body ("no_service",
		// "channel_not_found", "invalid_payload", ...) -- surface it so callers
		// (TestSlackWebhook's "Send test message" button in particular) can show
		// the user Slack's actual error, not just a bare status code. Bounded
		// read: the body comes from whatever URL the user configured, not
		// necessarily Slack's real servers.
		bodyText := ""
		if bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSlackErrorBodyLen)); readErr == nil {
			bodyText = strings.TrimSpace(string(bodyBytes))
		}
		var sanitized error
		if bodyText != "" {
			sanitized = fmt.Errorf("slack webhook request failed: status %d: %s", resp.StatusCode, bodyText)
		} else {
			sanitized = fmt.Errorf("slack webhook request failed: status %d", resp.StatusCode)
		}
		n.recordDelivery(false, sanitized.Error())
		log.Warn("SlackNotifier: send failed", "error", sanitized)
		return sanitized
	}

	n.recordDelivery(true, "")
	return nil
}

// recordDelivery updates the delivery-status snapshot under n.mu. Logs at
// Info only on a failure->success state transition, avoiding log spam on a
// working integration (per the plan's Observability Plan).
func (n *SlackNotifier) recordDelivery(success bool, errMsg string) {
	n.mu.Lock()
	wasFailing := n.lastDeliveryAttempt && !n.lastDeliverySuccess
	n.lastDeliveryAt = time.Now()
	n.lastDeliverySuccess = success
	n.lastDeliveryError = errMsg
	n.lastDeliveryAttempt = true
	n.mu.Unlock()

	if success && wasFailing {
		log.Info("SlackNotifier: send succeeded after prior failure")
	}
}

// dispatchAsync runs fn on a new goroutine with panic recovery and a
// slackDispatchTimeout-bounded context — the non-blocking guarantee for
// every Notify*/MaybeNotify* method lives here, not with the caller.
func (n *SlackNotifier) dispatchAsync(ctx context.Context, fn func(ctx context.Context)) {
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Error("SlackNotifier: recovered from panic", "panic", r)
			}
		}()
		sendCtx, cancel := context.WithTimeout(ctx, slackDispatchTimeout)
		defer cancel()
		fn(sendCtx)
	}()
}

// NotifyReviewQueueItem sends a Slack notification for a new review-queue
// item. No-ops cleanly (no HTTP call) when no webhook is configured. The
// call itself is non-blocking; any send failure is logged and swallowed —
// this method never returns an error to the caller.
func (n *SlackNotifier) NotifyReviewQueueItem(ctx context.Context, cfg *config.Config, item *queue.ReviewItem, dashboardURL string) {
	n.dispatchAsync(ctx, func(ctx context.Context) {
		webhookURL, err := resolveSlackWebhookURL(cfg)
		if err != nil {
			log.Warn("SlackNotifier: failed to resolve webhook url", "error", err)
			return
		}
		if webhookURL == "" {
			return
		}

		primary := fmt.Sprintf("*%s* needs attention: %s", escapeSlackMrkdwn(questionkit.SanitizeNotificationText(item.SessionName)), item.Reason.String())
		blocks := []slackBlock{
			{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: primary}},
		}
		if item.Context != "" {
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: truncateForSlackBlock(escapeSlackMrkdwn(questionkit.SanitizeNotificationText(item.Context)), maxSlackBlockTextLen)},
			})
		}
		if item.DiffStats != nil && item.DiffStats.Content != "" {
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: truncateForSlackBlock(escapeSlackMrkdwn(item.DiffStats.Content), maxSlackBlockTextLen)},
			})
		}
		if dashboardURL != "" {
			link := dashboardURL + "/?session=" + item.SessionID
			linkText := fmt.Sprintf("<%s|View %s>", link, escapeSlackMrkdwn(questionkit.SanitizeNotificationText(item.SessionName)))
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: linkText},
			})
		}

		payload := slackWebhookPayload{Text: primary, Blocks: blocks}
		_ = n.postToSlack(ctx, webhookURL, payload) // failure already logged by postToSlack
	})
}

// NotifyApprovalPending sends a Slack notification for a new pending
// approval. No-ops cleanly when no webhook is configured. Non-blocking; any
// send failure is logged and swallowed.
func (n *SlackNotifier) NotifyApprovalPending(ctx context.Context, cfg *config.Config, approval *approvalkit.PendingApproval, sessionName, dashboardURL string) {
	n.dispatchAsync(ctx, func(ctx context.Context) {
		webhookURL, err := resolveSlackWebhookURL(cfg)
		if err != nil {
			log.Warn("SlackNotifier: failed to resolve webhook url", "error", err)
			return
		}
		if webhookURL == "" {
			return
		}

		displayName := sessionName
		if displayName == "" {
			displayName = approval.SessionID
		}
		primary := fmt.Sprintf("*%s* is waiting for approval to use *%s*", escapeSlackMrkdwn(questionkit.SanitizeNotificationText(displayName)), escapeSlackMrkdwn(questionkit.SanitizeNotificationText(approval.ToolName)))
		blocks := []slackBlock{
			{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: primary}},
		}

		detail := BuildApprovalMessage(approval)
		if detail != "" {
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: truncateForSlackBlock(escapeSlackMrkdwn(questionkit.SanitizeNotificationText(detail)), maxSlackBlockTextLen)},
			})
		}

		if dashboardURL != "" {
			link := dashboardURL + "/?session=" + approval.SessionID
			linkText := fmt.Sprintf("<%s|View %s>", link, escapeSlackMrkdwn(questionkit.SanitizeNotificationText(displayName)))
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: linkText},
			})
		}

		// Approve/Deny buttons (Phase 2): values encode "<approvalID>:allow/deny",
		// which SlackInteractiveHandler splits apart on a verified click.
		if cfg.Slack.ApprovalEnabled {
			blocks = append(blocks, slackBlock{
				Type: "actions",
				Elements: []slackButtonElement{
					{
						Type:     "button",
						Text:     &slackBlockText{Type: "plain_text", Text: "Approve"},
						Value:    approval.ID + ":allow",
						ActionID: "approve",
						Style:    "primary",
					},
					{
						Type:     "button",
						Text:     &slackBlockText{Type: "plain_text", Text: "Deny"},
						Value:    approval.ID + ":deny",
						ActionID: "deny",
						Style:    "danger",
					},
				},
			})
		}

		payload := slackWebhookPayload{Text: primary, Blocks: blocks}
		_ = n.postToSlack(ctx, webhookURL, payload) // failure already logged by postToSlack
	})
}

// NotifyGuidanceRequest tells the owner a question is waiting. No-ops without a
// webhook; non-blocking. path is the dashboard path that opens the question.
func (n *SlackNotifier) NotifyGuidanceRequest(ctx context.Context, cfg *config.Config, title, question, dashboardURL, path string) {
	n.notifyGuidance(ctx, cfg, title, []string{question}, dashboardURL, path)
}

// notifyGuidance posts lines as separate lines; each is sanitized on its own, so
// text inside one cannot add another.
func (n *SlackNotifier) notifyGuidance(ctx context.Context, cfg *config.Config, title string, lines []string, dashboardURL, path string) {
	body := make([]string, len(lines))
	for i, l := range lines {
		body[i] = escapeSlackMrkdwn(questionkit.SanitizeNotificationText(l))
	}
	n.dispatchAsync(ctx, func(ctx context.Context) {
		webhookURL, err := resolveSlackWebhookURL(cfg)
		if err != nil {
			log.Warn("SlackNotifier: failed to resolve webhook url", "error", err)
			return
		}
		if webhookURL == "" {
			return
		}
		primary := fmt.Sprintf("*%s*", escapeSlackMrkdwn(questionkit.SanitizeNotificationText(title)))
		blocks := []slackBlock{
			{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: primary}},
			{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: truncateForSlackBlock(strings.Join(body, "\n"), maxSlackBlockTextLen)}},
		}
		if dashboardURL != "" {
			linkText := fmt.Sprintf("<%s%s|Answer in Stapler Squad>", dashboardURL, path)
			blocks = append(blocks, slackBlock{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: linkText}})
		}
		_ = n.postToSlack(ctx, webhookURL, slackWebhookPayload{Text: primary, Blocks: blocks}) // failure already logged
	})
}

// MaybeNotifyQueueDepthThreshold implements the edge-triggered digest latch:
// fires exactly one Slack digest per crossing above threshold, resetting
// when depth drops back below it. threshold <= 0 always returns false.
// depth and threshold are both plain ints — do not swap them, it silently
// inverts the crossing logic with no compiler error (primitive-obsession
// checklist).
func (n *SlackNotifier) MaybeNotifyQueueDepthThreshold(ctx context.Context, cfg *config.Config, depth, threshold int, dashboardURL string) (fired bool) {
	if threshold <= 0 {
		return false
	}

	n.mu.Lock()
	switch {
	case depth >= threshold && !n.thresholdCrossed:
		n.thresholdCrossed = true
		fired = true
	case depth < threshold:
		n.thresholdCrossed = false
	}
	n.mu.Unlock()

	if !fired {
		return false
	}

	n.dispatchAsync(ctx, func(ctx context.Context) {
		webhookURL, err := resolveSlackWebhookURL(cfg)
		if err != nil {
			log.Warn("SlackNotifier: failed to resolve webhook url", "error", err)
			return
		}
		if webhookURL == "" {
			return
		}

		primary := fmt.Sprintf("%d items pending in the review queue", depth)
		blocks := []slackBlock{
			{Type: "section", Text: &slackBlockText{Type: "mrkdwn", Text: primary}},
		}
		if dashboardURL != "" {
			link := dashboardURL + "/review-queue"
			linkText := fmt.Sprintf("<%s|View review queue>", link)
			blocks = append(blocks, slackBlock{
				Type: "section",
				Text: &slackBlockText{Type: "mrkdwn", Text: linkText},
			})
		}

		payload := slackWebhookPayload{Text: primary, Blocks: blocks}
		_ = n.postToSlack(ctx, webhookURL, payload) // failure already logged by postToSlack
	})

	return true
}

// GetDeliveryStatus returns a thread-safe snapshot of the notifier's most
// recent send outcome: attempted is false until the first postToSlack call
// ever completes.
func (n *SlackNotifier) GetDeliveryStatus() (attempted, success bool, errMsg string, at time.Time) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.lastDeliveryAttempt, n.lastDeliverySuccess, n.lastDeliveryError, n.lastDeliveryAt
}
