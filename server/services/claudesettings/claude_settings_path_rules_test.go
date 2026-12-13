package claudesettings

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

type pathRuleEnv struct{ home, cwd string }

func newPathRuleEnv(t *testing.T) pathRuleEnv {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, err := os.UserHomeDir() // only used to build paths; nothing under it is touched
	require.NoError(t, err)
	e := pathRuleEnv{home: home, cwd: filepath.Join(root, "repo")}
	require.NoError(t, os.MkdirAll(e.cwd, 0o750))
	return e
}

// classify runs one tool call against the settings rules plus a catch-all allow at the
// seed allow tier, so a rule that fails to match is visible as "allow".
func (e pathRuleEnv) classify(rules []classifier.Rule, tool, key, path string) classifier.ClassificationDecision {
	all := append([]classifier.Rule{{
		RuleMeta: classifier.RuleMeta{ID: "catch-all-allow", Priority: 500, Enabled: true},
		ToolName: tool, Decision: classifier.AutoAllow,
	}}, rules...)
	c := classifier.NewRuleBasedClassifier()
	c.ReplaceRules(all)
	input := map[string]interface{}{}
	if path != "" {
		input[key] = path
	}
	return c.Classify(classifier.PermissionRequestPayload{ToolName: tool, ToolInput: input, Cwd: e.cwd},
		classifier.ClassificationContext{Cwd: e.cwd}).Decision
}

func (e pathRuleEnv) rules(label string, allow, deny []string) []classifier.Rule {
	return append(claudeAllowsToRules(allow, 150, label), claudeDeniesToRules(deny, 150, label)...)
}

func TestClaudeFileRules_should_DenyByTargetPath_When_DenyNamesAFileTool(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	in := func(rel string) string { return filepath.Join(e.cwd, rel) }
	outside := filepath.Join(filepath.Dir(e.cwd), "elsewhere", "secrets", "k")

	tests := []struct {
		deny, tool, key, path string
		denied                bool
	}{
		{"Read(./secrets/**)", "Read", "file_path", in("secrets/key.pem"), true},
		{"Read(./secrets/**)", "Read", "file_path", "secrets/key.pem", true},
		{"Read(./secrets/**)", "Read", "file_path", in("src/../secrets/key.pem"), true},
		{"Read(./secrets/**)", "Read", "file_path", in("src/main.go"), false},
		{"Read(./secrets/**)", "Read", "file_path", outside, false},
		{"Read(secrets/**)", "Read", "file_path", in("vendor/pkg/secrets/k"), true},
		{"Read(src/private/**)", "Read", "file_path", in("vendor/src/private/k"), false},
		{"Read(.env)", "Read", "file_path", in("a/b/.env"), true},
		{"Read(./.env)", "Read", "file_path", in(".env"), true},
		{"Read(*.env)", "Read", "file_path", in("prod.env"), true},
		{"Read(docs)", "Read", "file_path", in("docs/a/b.md"), true},
		{"Read(/build/*)", "Read", "file_path", in("build/out"), true},
		{"Read(//**/id_rsa)", "Read", "file_path", outside + "/id_rsa", true},
		{"Read(~/.ssh/**)", "Read", "file_path", filepath.Join(e.home, ".ssh", "id_rsa"), true},
		{"Read(~/.ssh/**)", "Read", "file_path", "~/.ssh/id_rsa", true},
		{"Read(./secrets/**)", "Grep", "path", in("secrets"), true},
		{"Read(./secrets/**)", "Glob", "path", in("secrets/sub"), true},
		{"Read(./secrets/**)", "Edit", "file_path", in("secrets/k"), true},
		{"Read(./secrets/**)", "Write", "file_path", in("secrets/new"), true},
		{"Read(./secrets/**)", "NotebookEdit", "notebook_path", in("secrets/n.ipynb"), false},
		{"Edit(./secrets/**)", "Write", "file_path", in("secrets/k"), true},
		{"Edit(./secrets/**)", "MultiEdit", "file_path", in("secrets/k"), true},
		{"Edit(./secrets/**)", "NotebookEdit", "notebook_path", in("secrets/n.ipynb"), true},
		{"Edit(./secrets/**)", "Read", "file_path", in("secrets/k"), false},
		{"Edit(./Finance (2024)/**)", "Edit", "file_path", in("Finance (2024)/q1"), true},
		{"Read(a{b,c})", "Read", "file_path", in("ab"), false},
	}
	for _, tt := range tests {
		got := e.classify(e.rules("project", nil, []string{tt.deny}), tt.tool, tt.key, tt.path)
		want := classifier.AutoAllow
		if tt.denied {
			want = classifier.AutoDeny
		}
		assert.Equal(t, want, got, "deny %s on %s %s", tt.deny, tt.tool, tt.path)
	}
}

func TestClaudeFileRules_should_AnchorSlashPatternsAtClaudeDir_When_RuleIsUserLevel(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	rules := e.rules("global", nil, []string{"Read(/secrets/**)"})

	assert.Equal(t, classifier.AutoDeny, e.classify(rules, "Read", "file_path", filepath.Join(e.home, ".claude", "secrets", "k")))
	assert.Equal(t, classifier.AutoAllow, e.classify(rules, "Read", "file_path", filepath.Join(e.cwd, "secrets", "k")))
}

func TestClaudeFileRules_should_DenyThroughSymlinks_When_EitherPathMatches(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	require.NoError(t, os.MkdirAll(filepath.Join(e.cwd, "secrets"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(e.cwd, "secrets", "k"), []byte("x"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(e.cwd, "secrets"), filepath.Join(e.cwd, "alias")))
	rules := e.rules("project", nil, []string{"Read(./secrets/**)"})

	assert.Equal(t, classifier.AutoDeny, e.classify(rules, "Read", "file_path", filepath.Join(e.cwd, "alias", "k")))
	assert.Equal(t, classifier.AutoDeny, e.classify(rules, "Read", "file_path", filepath.Join(e.cwd, "alias", "not-yet-created")))
}

// Claude Code does not match these path rules at all; asking is the safe reading of a deny.
func TestClaudeFileRules_should_Ask_When_DenyUsesAPathFormClaudeDoesNotMatch(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	target := filepath.Join(e.cwd, "docs", "a")
	for _, tool := range []string{"Write", "Glob", "Grep"} {
		rules := e.rules("project", nil, []string{tool + "(docs/**)"})
		assert.Equal(t, classifier.Escalate, e.classify(rules, tool, "file_path", target), tool)
	}
}

func TestClaudeFileRules_should_AddNoAutoApproval_When_AllowIsPathScoped(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	c := classifier.NewRuleBasedClassifier()
	c.ReplaceRules(e.rules("project", []string{"Read(./docs/**)", "Edit(*.md)", "Read(**/x)"}, nil))
	for _, tool := range []string{"Read", "Edit", "Write"} {
		for _, p := range []string{"docs/a.md", "x"} {
			got := c.Classify(classifier.PermissionRequestPayload{ToolName: tool, Cwd: e.cwd,
				ToolInput: map[string]interface{}{"file_path": filepath.Join(e.cwd, p)}}, classifier.ClassificationContext{Cwd: e.cwd})
			assert.Equal(t, classifier.Escalate, got.Decision, "%s %s", tool, p)
		}
	}
}

func TestClaudeFileRules_should_AllowOnlyInsideWorkingDirectory_When_AllowIsStarOnly(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	c := classifier.NewRuleBasedClassifier()
	c.ReplaceRules(e.rules("project", []string{"Edit(**)"}, nil))
	decide := func(p string) classifier.ClassificationDecision {
		return c.Classify(classifier.PermissionRequestPayload{ToolName: "Edit", Cwd: e.cwd,
			ToolInput: map[string]interface{}{"file_path": p}}, classifier.ClassificationContext{Cwd: e.cwd}).Decision
	}

	assert.Equal(t, classifier.AutoAllow, decide(filepath.Join(e.cwd, "a")))
	assert.Equal(t, classifier.Escalate, decide(filepath.Join(filepath.Dir(e.cwd), "a")))
	require.NoError(t, os.Symlink(filepath.Dir(e.cwd), filepath.Join(e.cwd, "out")))
	assert.Equal(t, classifier.Escalate, decide(filepath.Join(e.cwd, "out", "a")))
}
