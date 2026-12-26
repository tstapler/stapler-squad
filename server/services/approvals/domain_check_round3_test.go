package approvals

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
)

func preToolUseWithEnv(t *testing.T, checker *domainage.DomainAgeChecker, command string, env map[string]string) *hookReplyView {
	t.Helper()
	service := NewHookClassifier(&hookPolicyStub{result: classifier.ClassificationResult{Decision: classifier.AutoAllow}}, nil)
	service.SetDomainChecker(checker, interactiveFinder())
	request := hookRequest("Bash")
	request.Payload.ToolInput = map[string]interface{}{"command": command}
	request.Context.Env = map[string]string{SessionUUIDEnv: testSessionUUID}
	for k, v := range env {
		request.Context.Env[k] = v
	}
	reply, err := service.Classify(context.Background(), request)
	require.NoError(t, err)
	if reply.Output == nil {
		return &hookReplyView{}
	}
	return &hookReplyView{decision: reply.Output.HookSpecificOutput.PermissionDecision, reason: reply.Output.HookSpecificOutput.PermissionDecisionReason}
}

type hookReplyView struct{ decision, reason string }

// A variable is never read from the environment, even when nothing sets it: the host
// is unverified, and a command the extractor cannot read asks without naming a host.
func TestHookClassifier_Classify_should_Ask_When_HostIsAVariable(t *testing.T) {
	t.Parallel()
	checker := newDomainChecker(400 * 24 * time.Hour)
	env := map[string]string{"API_URL": "https://github.com/v1", "U": "github.com"}

	for _, command := range []string{`curl "$API_URL/items"`, `curl https://$U/x`, `curl $(cat url.txt)`} {
		view := preToolUseWithEnv(t, checker, command, env)
		assert.Equal(t, "ask", view.decision, command)
	}
	view := preToolUseWithEnv(t, checker, `c=curl; $c github.com`, env)
	assert.Equal(t, "ask", view.decision)
	assert.Contains(t, view.reason, "could not be determined")
}
