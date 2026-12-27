package claudesettings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

func (e pathRuleEnv) call(rules []classifier.Rule, tool string, input map[string]interface{}) classifier.ClassificationDecision {
	all := append([]classifier.Rule{{
		RuleMeta: classifier.RuleMeta{ID: "catch-all-allow", Priority: 500, Enabled: true},
		ToolName: tool, Decision: classifier.AutoAllow,
	}}, rules...)
	c := classifier.NewRuleBasedClassifier()
	c.ReplaceRules(all)
	return c.Classify(classifier.PermissionRequestPayload{ToolName: tool, ToolInput: input, Cwd: e.cwd},
		classifier.ClassificationContext{Cwd: e.cwd}).Decision
}

func filePath(p string) map[string]interface{} { return map[string]interface{}{"file_path": p} }

func TestClaudeFileRules_should_DenyEveryCoveredTool_When_SpecIsOnlyStars(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	target := filepath.Join(e.cwd, "a")
	for deny, tools := range map[string][]string{
		"Write(***)":  {"Write"},
		"Write(****)": {"Write"},
		"Edit(**)":    {"Edit", "Write", "MultiEdit", "NotebookEdit", "Update"},
		"Read(*)":     {"Read", "Grep", "Glob", "Edit", "Write", "NotebookRead"},
		"Read(***)":   {"Read", "Grep"},
	} {
		for _, tool := range tools {
			got := e.call(e.rules("project", nil, []string{deny}), tool, filePath(target))
			assert.Equal(t, classifier.AutoDeny, got, "%s on %s", deny, tool)
		}
	}
	allow := e.rules("project", []string{"Edit(***)"}, nil)
	assert.Equal(t, "Edit", allow[0].ToolName)
	assert.False(t, allow[0].Path.Match(classifier.PathTarget{ToolName: "Edit", Cwd: e.cwd, ToolInput: filePath(filepath.Dir(e.cwd))}))
}

func TestClaudeFileRules_should_Ask_When_ASearchCouldReachADeniedPath(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	for _, d := range []string{"secrets/sub", "src"} {
		require.NoError(t, os.MkdirAll(filepath.Join(e.cwd, d), 0o750))
	}
	require.NoError(t, os.WriteFile(filepath.Join(e.cwd, "src", "a.go"), nil, 0o600))
	search := func(p string) map[string]interface{} {
		if p == "" {
			return map[string]interface{}{"pattern": "TOKEN"}
		}
		return map[string]interface{}{"pattern": "TOKEN", "path": p}
	}
	secrets := e.rules("project", nil, []string{"Read(./secrets/**)"})
	dotenv := e.rules("project", nil, []string{"Read(.env)"})
	absent := e.rules("project", nil, []string{"Read(./nothing-here/**)"})

	assert.Equal(t, classifier.Escalate, e.call(secrets, "Grep", search("")))
	assert.Equal(t, classifier.Escalate, e.call(secrets, "Grep", search(e.cwd)))
	assert.Equal(t, classifier.Escalate, e.call(secrets, "Grep", search(filepath.Dir(e.cwd))))
	assert.Equal(t, classifier.AutoDeny, e.call(secrets, "Grep", search(filepath.Join(e.cwd, "secrets"))))
	assert.Equal(t, classifier.AutoAllow, e.call(secrets, "Grep", search(filepath.Join(e.cwd, "src"))))
	assert.Equal(t, classifier.AutoAllow, e.call(absent, "Grep", search("")))
	assert.Equal(t, classifier.Escalate, e.call(dotenv, "Grep", search("")))
	assert.Equal(t, classifier.AutoAllow, e.call(dotenv, "Grep", search(filepath.Join(e.cwd, "src", "a.go"))))

	glob := func(pattern string) map[string]interface{} { return map[string]interface{}{"pattern": pattern} }
	assert.Equal(t, classifier.AutoDeny, e.call(secrets, "Glob", glob("secrets/**/*.pem")))
	assert.Equal(t, classifier.AutoDeny, e.call(secrets, "Glob", glob(filepath.Join(e.cwd, "secrets", "*"))))
	assert.Equal(t, classifier.Escalate, e.call(secrets, "Glob", glob("**/*.pem")))
	assert.Equal(t, classifier.AutoAllow, e.call(secrets, "Glob", glob("src/*.go")))
}

func TestClaudeFileRules_should_DenyEverythingUnderHome_When_SpecIsBareTilde(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	rules := e.rules("project", nil, []string{"Read(~)"})
	assert.Equal(t, classifier.AutoDeny, e.call(rules, "Read", filePath(filepath.Join(e.home, "x", "y"))))
	assert.Equal(t, classifier.AutoDeny, e.call(rules, "Read", filePath("~")))
	assert.Equal(t, classifier.AutoAllow, e.call(rules, "Read", filePath(filepath.Join(e.cwd, "a"))))
}

func TestClaudeFileRules_should_FollowDanglingLinks_When_TheTargetDoesNotExist(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	outside := filepath.Join(filepath.Dir(e.cwd), "outside")
	require.NoError(t, os.Symlink(filepath.Join(e.cwd, "secrets", "new"), filepath.Join(e.cwd, "innocent")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "new"), filepath.Join(e.cwd, "leaves")))
	require.NoError(t, os.Symlink("loop", filepath.Join(e.cwd, "loop")))

	denied := e.rules("project", nil, []string{"Edit(./secrets/**)"})
	assert.Equal(t, classifier.AutoDeny, e.call(denied, "Write", filePath(filepath.Join(e.cwd, "innocent"))))

	inside := e.rules("project", []string{"Edit(**)"}, nil)[0].Path.Match
	for _, name := range []string{"leaves", "loop"} {
		assert.False(t, inside(classifier.PathTarget{ToolName: "Write", Cwd: e.cwd, ToolInput: filePath(filepath.Join(e.cwd, name))}), name)
	}
}

func TestClaudeSpecifierRules_should_MatchTheToolInput_When_ToolHasNoCommand(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	url := func(u string) map[string]interface{} { return map[string]interface{}{"url": u} }
	tests := []struct {
		deny, tool string
		input      map[string]interface{}
		want       classifier.ClassificationDecision
	}{
		{"WebFetch(domain:example.com)", "WebFetch", url("https://Example.COM./a"), classifier.AutoDeny},
		{"WebFetch(domain:example.com)", "WebFetch", url("https://a&b@example.com/"), classifier.AutoDeny},
		{"WebFetch(domain:example.com)", "WebFetch", url("https://api.example.com/"), classifier.AutoAllow},
		{"WebFetch(domain:*.example.com)", "WebFetch", url("https://a.b.example.com/"), classifier.AutoDeny},
		{"WebFetch(domain:*.example.com)", "WebFetch", url("https://example.com/"), classifier.AutoAllow},
		{"WebFetch(domain:example.*)", "WebFetch", url("https://example.org/"), classifier.AutoDeny},
		{"WebFetch(domain:example.*)", "WebFetch", url("https://example.evil.com/"), classifier.AutoAllow},
		{"WebFetch(domain:*)", "WebFetch", url("https://anything.dev/"), classifier.AutoDeny},
		{"Agent(Explore)", "Agent", map[string]interface{}{"subagent_type": "Explore"}, classifier.AutoDeny},
		{"Agent(Explore)", "Agent", map[string]interface{}{"subagent_type": "Plan"}, classifier.AutoAllow},
		{"Agent(model:opus)", "Agent", map[string]interface{}{"model": "opus"}, classifier.AutoDeny},
		{"Agent(isolation:*)", "Agent", map[string]interface{}{}, classifier.AutoAllow},
		{"mcp__srv__tool(whatever)", "mcp__srv__tool", map[string]interface{}{}, classifier.Escalate},
		{"WebSearch(something odd)", "WebSearch", map[string]interface{}{}, classifier.Escalate},
	}
	for _, tt := range tests {
		got := e.call(e.rules("project", nil, []string{tt.deny}), tt.tool, tt.input)
		assert.Equal(t, tt.want, got, "%s on %v", tt.deny, tt.input)
	}
	allow := e.rules("project", []string{"WebFetch(domain:example.com)"}, nil)
	assert.False(t, allow[0].Path.Match(classifier.PathTarget{ToolName: "WebFetch", ToolInput: url("https://example.com")}))
}
