package approvals

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
	"github.com/tstapler/stapler-squad/server/services/domainage"
	"github.com/tstapler/stapler-squad/testutil"
)

func preToolUseWithEnv(t *testing.T, checker *domainage.DomainAgeChecker, command string, env map[string]string) string {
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
		return ""
	}
	return reply.Output.HookSpecificOutput.PermissionDecision
}

// A host written with a variable is checked as what the variable holds, as long as
// nothing in the command can change it.
func TestHookClassifier_Classify_should_CheckTheValue_When_HostIsAnUnchangedVariable(t *testing.T) {
	t.Parallel()
	checker := newDomainChecker(400 * 24 * time.Hour)
	env := map[string]string{"API_URL": "https://api.sketchy-newdomain.xyz/v1"}

	require.Equal(t, "ask", preToolUseWithEnv(t, checker, `curl "$API_URL/items"`, env), "not looked up yet")
	require.NoError(t, testutil.WaitForCondition(func() bool {
		_, known := checker.Cached("sketchy-newdomain.xyz")
		return known
	}, testutil.FastWaitConfig()))

	assert.Equal(t, "allow", preToolUseWithEnv(t, checker, `curl "$API_URL/items"`, env))
	assert.Equal(t, "ask", preToolUseWithEnv(t, checker, `API_URL=https://evil.xyz curl "$API_URL/items"`, env), "the command sets it")
	assert.Equal(t, "ask", preToolUseWithEnv(t, checker, `curl "$OTHER"`, env), "not in the environment")
}
