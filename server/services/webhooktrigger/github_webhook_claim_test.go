package webhooktrigger

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/github"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// heldRouter blocks its first call until release is closed.
type heldRouter struct {
	fakePRFixEventRouter
	once             sync.Once
	entered, release chan struct{}
}

func (r *heldRouter) TriggerPRFixForEvent(ctx context.Context, repo github.RepoRef, number int) (bool, error) {
	first := false
	r.once.Do(func() { first = true })
	if first {
		close(r.entered)
		<-r.release
	}
	return r.fakePRFixEventRouter.TriggerPRFixForEvent(ctx, repo, number)
}

func TestHandlePRFixEvent_should_RouteOnce_When_SameDeliveryArrivesWhileInFlight(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	infra.Cfg.FeatureFlags["pr_event_webhooks"] = true
	newGitHubPushWorkflow(t, infra, "gh-inflight", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	router := &heldRouter{entered: make(chan struct{}), release: make(chan struct{})}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, router, nil)
	body := checkRunFailureBody(t)

	done := make(chan struct{})
	var release sync.Once
	open := func() { release.Do(func() { close(router.release) }) }
	t.Cleanup(open)
	go func() {
		defer close(done)
		doPRFixEventRequest(t, h, "check_run", body, "first", sign("s3cr3t", body))
	}()
	select {
	case <-router.entered:
	case <-time.After(10 * time.Second):
		t.Fatal("first delivery never reached the router")
	}

	rec := doPRFixEventRequest(t, h, "check_run", body, "second", sign("s3cr3t", body))
	open()
	<-done

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 1, router.callCount())
}

func TestHandlePullRequestEvent_should_InvalidateOnce_When_ReopenedDeliveryRepeats(t *testing.T) {
	infra := svctest.NewWebhookTestInfra(t)
	newGitHubPushWorkflow(t, infra, "gh-reopen-dedup", "s3cr3t", "tstapler/stapler-squad", "main", "x")
	invalidator := &spyPollerInvalidator{}
	h := NewGitHubWebhookHandler(infra.WorkflowRepo, infra.Scheduler, infra.FireEvents, infra.Cfg, &fakePRFixEventRouter{}, invalidator)
	body := pullRequestEventBody(t, "reopened")

	for _, header := range []string{"a", "b"} {
		assert.Equal(t, http.StatusOK, doPRFixEventRequest(t, h, "pull_request", body, header, sign("s3cr3t", body)).Code)
	}

	require.Len(t, invalidator.reopened, 1)
}
