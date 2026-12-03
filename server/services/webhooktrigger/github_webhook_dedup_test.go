package webhooktrigger

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// Not parallel: svctest.NewWebhookTestInfra uses t.Setenv.
func TestGitHubWebhookHandler_should_DeduplicatePushByBody_When_Redelivered(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	newGitHubPushWorkflow(t, infra, "gh-push-dedup", "s3cr3t", "tstapler/stapler-squad", "main", "Review {{.head_commit.message}}")
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, nil, nil)
	body := githubPushBody(t, "tstapler/stapler-squad", "main", "fix the bug")
	sig := sign("s3cr3t", body)

	for _, header := range []string{"delivery-a", "delivery-b", ""} {
		assert.Equal(t, http.StatusOK, doGitHubWebhookRequest(t, h, body, header, sig).Code)
	}

	assert.Equal(t, int32(1), infra.SessionSvc.CallCount.Load())
}

func TestHandlePRFixEvent_should_DeduplicateByBody_When_Redelivered(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-prfix-dedup", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &fakePRFixEventRouter{matched: true}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
	body := checkRunFailureBody(t)

	// Rows from unverified requests stay outside the body-key namespace.
	doPRFixEventRequest(t, h, "check_run", body, "sha256:"+sha256Hex(body), "sha256=bad")
	for _, header := range []string{"delivery-a", "delivery-b", ""} {
		assert.Equal(t, http.StatusOK, doPRFixEventRequest(t, h, "check_run", body, header, sign("s3cr3t", body)).Code)
	}

	assert.Equal(t, 1, router.callCount())
}
