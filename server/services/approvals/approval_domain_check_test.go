package approvals

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
	"github.com/tstapler/stapler-squad/testutil"
)

type rdapFunc func(*http.Request) (*http.Response, error)

func (f rdapFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func failingDomainChecker() *domainage.DomainAgeChecker {
	checker := domainage.NewDomainAgeChecker(true)
	checker.SetTransport(rdapFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("offline")
	}))
	return checker
}

func rateLimitedDomainChecker() *domainage.DomainAgeChecker {
	checker := domainage.NewDomainAgeChecker(true)
	checker.SetTransport(rdapFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusTooManyRequests, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
	}))
	return checker
}

func TestHandlePermissionRequest_should_AskAHuman_When_TheDomainLookupFails(t *testing.T) {
	t.Parallel()
	for name, checker := range map[string]func() *domainage.DomainAgeChecker{
		"transport error": failingDomainChecker,
		"rate limited":    rateLimitedDomainChecker,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newAutonomousEnv(5*time.Second, classifier.AutoAllow)
			e.h.SetDomainChecker(checker())
			queued := resolveWhenQueued(t, e.store)

			rr := postPermissionRequestWithCommand(t, e.h, "s", "Bash", newDomainCmd)

			<-queued
			assert.Equal(t, "test cleanup", decisionMessage(t, rr), "the human decision is what the hook receives")
			assert.Zero(t, e.llm.calls.Load())
		})
	}
}

func TestHandlePermissionRequest_should_KeepTheDeny_When_TheDomainLookupFailsAndARuleDenies(t *testing.T) {
	t.Parallel()
	h, store := newTestHandler(5 * time.Second)
	h.SetClassifier(&countingClassifier{decision: classifier.AutoDeny})
	h.SetDomainChecker(failingDomainChecker())

	rr := postPermissionRequestWithCommand(t, h, "s", "Bash", newDomainCmd)

	assert.Equal(t, "deny", decisionBehavior(t, rr))
	assert.Empty(t, store.ListAll())
}

func preToolUse(t *testing.T, policy classifier.ClassificationDecision, checker *domainage.DomainAgeChecker, command string) string {
	t.Helper()
	service := NewHookClassifier(&hookPolicyStub{result: classifier.ClassificationResult{Decision: policy}}, nil)
	service.SetDomainChecker(checker)
	request := hookRequest("Bash")
	request.Payload.ToolInput = map[string]interface{}{"command": command}
	reply, err := service.Classify(context.Background(), request)
	require.NoError(t, err)
	if reply.Output == nil {
		return ""
	}
	return reply.Output.HookSpecificOutput.PermissionDecision
}

func TestHookClassifier_Classify_should_NotAllow_When_TheDomainIsNewOrUnchecked(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ask", preToolUse(t, classifier.AutoAllow, newDomainChecker(5*24*time.Hour), newDomainCmd), "not looked up yet")
	assert.Equal(t, "ask", preToolUse(t, classifier.Escalate, failingDomainChecker(), newDomainCmd))
	assert.Equal(t, "deny", preToolUse(t, classifier.AutoDeny, failingDomainChecker(), newDomainCmd))
	assert.Equal(t, "allow", preToolUse(t, classifier.AutoAllow, failingDomainChecker(), "curl https://github.com/a"))
	assert.Equal(t, "allow", preToolUse(t, classifier.AutoAllow, failingDomainChecker(), "ls"))
}

// The hook must answer within its client's 100ms budget, so it never waits for
// RDAP: the first call asks and starts the lookup, later calls use the cache.
func TestHookClassifier_Classify_should_UseTheCachedLookup_When_ItHasCompleted(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		age  time.Duration
		want string
	}{
		"established": {age: 400 * 24 * time.Hour, want: "allow"},
		"new":         {age: 5 * 24 * time.Hour, want: "ask"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checker := newDomainChecker(tc.age)
			require.Equal(t, "ask", preToolUse(t, classifier.AutoAllow, checker, newDomainCmd))
			require.NoError(t, testutil.WaitForCondition(func() bool {
				_, known := checker.Cached("sketchy-newdomain.xyz")
				return known
			}, testutil.FastWaitConfig()))

			assert.Equal(t, tc.want, preToolUse(t, classifier.AutoAllow, checker, newDomainCmd))
		})
	}
}
