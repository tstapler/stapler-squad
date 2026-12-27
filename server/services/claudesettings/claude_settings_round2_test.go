package claudesettings

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/tstapler/stapler-squad/pkg/classifier"
)

func TestClaudeSpecifierRules_should_DenyAll_When_SpecIsAStar(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	for deny, tool := range map[string]string{
		"WebFetch(*)": "WebFetch", "Agent(*)": "Agent", "Agent(**)": "Task", "WebSearch(*)": "WebSearch",
	} {
		got := e.call(e.rules("project", nil, []string{deny}), tool, map[string]interface{}{"url": "https://a.dev"})
		assert.Equal(t, classifier.AutoDeny, got, deny+" on "+tool)
	}
}

func TestClaudeSpecifierRules_should_CoverBothNames_When_RuleNamesTheAgentTool(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	rules := e.rules("project", nil, []string{"Agent(Explore)"})
	for _, tool := range []string{"Agent", "Task"} {
		assert.Equal(t, classifier.AutoDeny, e.call(rules, tool, map[string]interface{}{"subagent_type": "Explore"}), tool)
		assert.Equal(t, classifier.AutoAllow, e.call(rules, tool, map[string]interface{}{"subagent_type": "Plan"}), tool)
	}
}

func TestParamMatcher_should_MatchAcrossNewlines_When_ValueHasAWildcard(t *testing.T) {
	t.Parallel()
	match := paramMatcher("note", "start*end")
	input := func(v string) classifier.PathTarget {
		return classifier.PathTarget{ToolInput: map[string]interface{}{"note": v}}
	}
	assert.True(t, match(input("start\nmiddle\nend")))
	assert.True(t, match(input("start-end")))
	assert.False(t, match(input("start-end\nmore")))
	assert.False(t, match(input("xstart-end")))
}

func TestClaudeFileRules_should_DenyEveryEditTool_When_WriteClassSpecIsAStar(t *testing.T) {
	t.Parallel()
	e := newPathRuleEnv(t)
	target := filePath(filepath.Join(e.cwd, "a"))
	for _, deny := range []string{"Write(*)", "NotebookEdit(**)", "MultiEdit(*)", "Update(*)"} {
		for _, tool := range []string{"Edit", "Write", "MultiEdit", "NotebookEdit", "Update"} {
			input := target
			if tool == "NotebookEdit" {
				input = map[string]interface{}{"notebook_path": filepath.Join(e.cwd, "a.ipynb")}
			}
			assert.Equal(t, classifier.AutoDeny, e.call(e.rules("project", nil, []string{deny}), tool, input), deny+" on "+tool)
		}
	}
	for _, deny := range []string{"Grep(*)", "Glob(**)"} {
		assert.Equal(t, classifier.AutoDeny, e.call(e.rules("project", nil, []string{deny}), "Read", target), deny)
	}
}
