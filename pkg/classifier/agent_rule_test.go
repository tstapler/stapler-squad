package classifier

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestClassify_should_NeverSoftenADeny_When_AnAgentAddsAnEscalateRule(t *testing.T) {
	t.Parallel()
	rule := func(id string, d ClassificationDecision, priority int) Rule {
		return Rule{ToolName: "Probe", Decision: d, RuleMeta: RuleMeta{ID: id, Priority: priority, Enabled: true}}
	}
	for name, c := range map[string]struct {
		rules []Rule
		want  ClassificationDecision
	}{
		"deny below it":       {[]Rule{rule("agent-a", Escalate, 2000), rule("deny", AutoDeny, 0)}, AutoDeny},
		"deny below an allow": {[]Rule{rule("agent-a", Escalate, 2000), rule("allow", AutoAllow, 100), rule("deny", AutoDeny, 0)}, AutoDeny},
		"allow below it":      {[]Rule{rule("agent-a", Escalate, 2000), rule("allow", AutoAllow, 100)}, Escalate},
		"deny above it":       {[]Rule{rule("deny", AutoDeny, 100), rule("agent-a", Escalate, 0)}, AutoDeny},
	} {
		classifier := NewRuleBasedClassifier()
		classifier.ReplaceRules(c.rules)
		got := classifier.Classify(PermissionRequestPayload{ToolName: "Probe"}, ClassificationContext{})
		assert.Equal(t, c.want, got.Decision, name)
	}
}
