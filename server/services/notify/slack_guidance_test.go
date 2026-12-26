package notify

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/session/domain"
)

const neverWindow = 750 * time.Millisecond

func slackConfigFor(t *testing.T, webhookURL string) *config.Config {
	t.Helper()
	cfg := &config.Config{}
	key, err := cfg.GetOrCreateEncryptionKey()
	require.NoError(t, err)
	cfg.Slack.WebhookURLEncrypted, err = domain.EncryptToken(key, webhookURL)
	require.NoError(t, err)
	return cfg
}

func TestNotifyGuidanceRequest_should_PostQuestionAndLink_When_WebhookConfigured(t *testing.T) {
	t.Parallel()
	srv, ch := startCapturingSlackServer(t)

	NewSlackNotifier().NotifyGuidanceRequest(context.Background(), slackConfigFor(t, srv.URL),
		"Question waiting for your answer", "Ship <!channel>?", "http://dash", "/backlog?item=i1")

	body := string(waitForCapturedRequest(t, ch).body)
	assert.Contains(t, body, "Question waiting for your answer")
	assert.NotContains(t, body, "<!channel>")
	assert.Contains(t, body, "http://dash/backlog?item=i1")
}

func TestNotifyGuidanceRequest_should_SendNothing_When_NoWebhookConfigured(t *testing.T) {
	t.Parallel()
	n := NewSlackNotifier()

	n.NotifyGuidanceRequest(context.Background(), &config.Config{}, "t", "q", "http://dash", "/")

	assert.Never(t, func() bool { attempted, _, _, _ := n.GetDeliveryStatus(); return attempted }, neverWindow, neverWindow/10)
}
