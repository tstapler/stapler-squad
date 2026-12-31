package approvals

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

// Not parallel: it turns the flag on in an isolated config directory.
func TestHookClassifier_should_Ask_When_APolicyInputIsHeld(t *testing.T) {
	svctest.WithIsolatedStateDir(t)
	require.NoError(t, config.UpdateConfig(func(c *config.Config) error {
		c.FeatureFlags = map[string]bool{config.FlagPolicyInputProtection: true}
		return nil
	}))
	service := NewHookClassifier(classifier.NewRuleBasedClassifier(), nil)
	request := hookRequest("Write")
	request.Payload.ToolInput = map[string]interface{}{"file_path": "/repo/.claude/settings.json"}

	bypassed := request
	bypassed.RequestID = "bypassed"
	bypassed.Payload.PermissionMode = "bypassPermissions"
	refused, err := service.Classify(context.Background(), bypassed)
	require.NoError(t, err)
	require.NotNil(t, refused.Output)
	assert.Equal(t, "deny", refused.Output.HookSpecificOutput.PermissionDecision)

	reply, err := service.Classify(context.Background(), request)

	require.NoError(t, err)
	require.NotNil(t, reply.Output, "silence would leave the call to a native allow rule")
	assert.Equal(t, "PreToolUse", reply.Output.HookSpecificOutput.HookEventName)
	assert.Equal(t, "ask", reply.Output.HookSpecificOutput.PermissionDecision)
	assert.NotEmpty(t, reply.Output.HookSpecificOutput.PermissionDecisionReason)
}

func TestPreToolUseOutput_should_StaySilent_When_AnEscalationIsNotAPolicyHold(t *testing.T) {
	t.Parallel()
	assert.Nil(t, preToolUseOutput(classifier.ClassificationResult{Decision: classifier.Escalate, RuleID: "seed-escalate-gh-api"}, "bypassPermissions"))
}

type policyHoldClassifier struct{ ruleID string }

func (c policyHoldClassifier) Classify(classifier.PermissionRequestPayload, classifier.ClassificationContext) classifier.ClassificationResult {
	return classifier.ClassificationResult{Decision: classifier.Escalate, RuleID: c.ruleID, Reason: "held"}
}

func (policyHoldClassifier) BuildContext(string) classifier.ClassificationContext {
	return classifier.ClassificationContext{}
}

func TestAutonomousSession_should_NotAskTheReviewer_When_APolicyInputIsHeld(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		ruleID, want string
		asked        int64
	}{
		{classifier.RuleIDPolicyInput, "deny", 0},
		{"seed-escalate-gh-api", "allow", 1},
	} {
		h, _ := newTestHandler(200 * time.Millisecond)
		reviewer := &scriptedApprover{reply: "APPROVE: ok"}
		h.SetClassifier(policyHoldClassifier{ruleID: tc.ruleID})
		h.SetHeadlessPool(reviewer)
		h.SetAutonomousChecker(func(string) bool { return true })

		resp, rr := postPermissionRequest(t, h, "s1", "Write")

		require.Equal(t, http.StatusOK, rr.Code)
		assert.Equal(t, tc.want, resp.HookSpecificOutput.Decision.Behavior, tc.ruleID)
		assert.Equal(t, tc.asked, reviewer.calls.Load(), tc.ruleID)
	}
}
