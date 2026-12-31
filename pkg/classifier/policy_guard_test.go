package classifier

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/config"
)

func protectedClassifier(on bool) *RuleBasedClassifier {
	c := NewRuleBasedClassifierWithRefs(nil)
	c.protectPolicyInputs = func() bool { return on }
	return c
}

func toolCall(tool, value string) PermissionRequestPayload {
	key := "file_path"
	switch tool {
	case "Bash":
		key = "command"
	case "Grep":
		key = "path"
	case "NotebookEdit":
		key = "notebook_path"
	}
	return PermissionRequestPayload{ToolName: tool, ToolInput: map[string]interface{}{key: value}}
}

func TestPolicyGuard_should_HoldTheCallForAPerson_When_ItTouchesAPolicyInput(t *testing.T) {
	t.Parallel()
	c := protectedClassifier(true)
	for _, tc := range []struct{ tool, value string }{
		{"Write", "/repo/.claude/settings.json"},
		{"Write", ".claude/settings.local.json"},
		{"Edit", "~/.claude/settings.json"},
		{"MultiEdit", "/repo/.mcp.json"},
		{"Update", "/repo/.MCP.json"},
		{"NotebookEdit", "/home/u/.claude/hooks/x.ipynb"},
		{"Write", "/home/u/.claude/hooks/x.sh"},
		{"Write", "/home/u/.claude/plugins/p/hooks/hooks.json"},
		{"Write", "/home/u/.local/bin/ssq-hooks"},
		{"Write", "/usr/local/bin/ssq-hook-handler"},
		{"Write", "/etc/claude-code/managed-settings.json"},
		{"Edit", "/home/u/.stapler-squad/config.json"},
		{"Edit", "/home/u/.stapler-squad/instances/a/sessions.db"},
		{"Write", "/home/u/.stapler-squad/hooks/x"},
		{"Write", "/home/u/.stapler-squad/preferred_workspace"},
		{"Write", "/home/u/.config/stapler-squad/shared_rules.yaml"},
		{"Write", "/home/u/.config/opencode/plugin/ssq.js"},
		{"Write", "/home/u/.gemini/config/hooks.json"},
		{"Write", "/home/u/.pi/agent/extensions/ssq.ts"},
		{"Write", "/repo/.claude/worktrees/agent-1/.claude/settings.json"},
		{"Write", "/home/u/.stapler-squad/workspaces/h/worktrees/w/.mcp.json"},
		{"Write", "/home/u/.stapler-squad/repos/github.com/o/r/.claude/settings.json"},
		{"Write", "/repo/.claude/worktrees/agent-1/../../settings.json"},
		{"Read", "/home/u/.claude/.credentials.json"},
		{"Read", "~/.claude.json"},
		{"Read", "/home/u/.config/stapler-squad/config.json"},
		{"Read", "/home/u/.stapler-squad/auth/local-api-token"},
		{"Read", "/home/u/.stapler-squad/tls-key.pem"},
		{"Grep", "/home/u/.stapler-squad/auth"},
	} {
		got := c.Classify(toolCall(tc.tool, tc.value), ClassificationContext{Cwd: "/repo"})
		assert.Equal(t, RuleIDPolicyInput, got.RuleID, "%s %s", tc.tool, tc.value)
		assert.Equal(t, Escalate, got.Decision, "%s %s", tc.tool, tc.value)
	}
}

func TestPolicyGuard_should_LeaveTheCallAlone_When_ItIsOrdinaryWork(t *testing.T) {
	t.Parallel()
	c := protectedClassifier(true)
	cwd := "/home/u/.stapler-squad/workspaces/h/worktrees/w"
	for _, tc := range []struct{ tool, value string }{
		{"Write", cwd + "/main.go"},
		{"Write", "main.go"},
		{"Write", "/repo/.claude/worktrees/agent-1/main.go"},
		{"Edit", cwd + "/.claude/skills/x/SKILL.md"},
		{"Edit", cwd + "/.claude/rules/x.md"},
		{"Write", cwd + "/config/config.json"},
		{"Write", "/repo/cmd/ssq-hooks/main.go"},
		{"Write", "/repo/docs/claude-code/settings.json"},
		{"Write", "/repo/claude.com/page.md"},
		{"Write", "/home/u/.stapler-squad/repos/github.com/o/r/config.json"},
		{"Write", "/home/u/.stapler-squad/repos/github.com/o/r/data/sessions.db"},
		{"Write", "/home/u/.stapler-squad/logs/x.db"},
		{"Read", "/home/u/.stapler-squad/logs/staplersquad.log"},
		{"Write", "/home/u/.stapler-squad/rq-scratch/out.json"},
		{"Read", "/repo/.claude/settings.json"},
		{"Read", "/repo/.mcp.json"},
		{"Grep", "/home/u/.stapler-squad/logs"},
		{"Write", "/home/u/.stapler-squad/workspaces/h/triage-artifacts/i/research/a.md"},
		{"Write", "/home/u/.claude/plans/p-drafts/a.md"},
		{"Write", "/home/u/.claude/CLAUDE.md"},
		{"Write", "/home/u/.claude/projects/p/memory/MEMORY.md"},
		{"Glob", "/repo/.mcp.json"},
		{"Write", "/repo/build/ssq-hooks"},
		{"Write", "/repo/.claude/old-settings.json/notes.md"},
	} {
		got := c.Classify(toolCall(tc.tool, tc.value), ClassificationContext{Cwd: cwd})
		assert.NotEqual(t, RuleIDPolicyInput, got.RuleID, "%s %s", tc.tool, tc.value)
	}
}

func TestPolicyGuard_should_CoverTheAppConfigDirWhereverItIs(t *testing.T) {
	t.Parallel()
	appDir, err := config.GetConfigDir()
	require.NoError(t, err)
	require.NotNil(t, NewRuleBasedClassifierWithRefs(nil).protectPolicyInputs, "production constructor reads the flag")
	got := protectedClassifier(true).Classify(toolCall("Write", filepath.Join(appDir, "config.json")), ClassificationContext{Cwd: "/repo"})
	assert.Equal(t, RuleIDPolicyInput, got.RuleID)
}

// Documents the gap: shell commands are not judged by the guard.
func TestPolicyGuard_should_NotJudgeShellCommands(t *testing.T) {
	t.Parallel()
	c := protectedClassifier(true)
	for _, command := range []string{"cp /tmp/a .mcp.json", "cat ~/.claude/.credentials.json"} {
		got := c.Classify(toolCall("Bash", command), ClassificationContext{Cwd: "/repo"})
		assert.NotEqual(t, RuleIDPolicyInput, got.RuleID, command)
	}
}

func TestPolicyGuard_should_FollowSymlinks_When_TheLinkPointsAtAPolicyInput(t *testing.T) {
	t.Parallel()
	c := protectedClassifier(true)
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, ".claude"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte("{}"), 0o600))
	require.NoError(t, os.Symlink(".claude/settings.json", filepath.Join(dir, "innocent.json")))
	require.NoError(t, os.Symlink(".claude", filepath.Join(dir, "innocent-dir")))
	require.NoError(t, os.Symlink(".mcp.json", filepath.Join(dir, "dangling.json")))

	for _, target := range []string{"innocent.json", "innocent-dir/settings.local.json", "dangling.json"} {
		got := c.Classify(toolCall("Write", filepath.Join(dir, target)), ClassificationContext{Cwd: dir})
		assert.Equal(t, RuleIDPolicyInput, got.RuleID, target)
	}
}

// Not parallel: sets the variable that relocates Claude's config directory.
func TestPolicyGuard_should_CoverARelocatedClaudeConfigDir(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	for _, call := range []PermissionRequestPayload{
		toolCall("Write", filepath.Join(dir, "settings.json")),
		toolCall("Read", filepath.Join(dir, ".credentials.json")),
	} {
		got := protectedClassifier(true).Classify(call, ClassificationContext{Cwd: "/repo"})
		assert.Equal(t, RuleIDPolicyInput, got.RuleID, "%v", call)
	}
}

func TestPolicyGuard_should_OutrankAnyAllowRule_When_OnAndNeverAllowedByAReviewer(t *testing.T) {
	t.Parallel()
	allowAll := Rule{
		ToolName: "Write", Decision: AutoAllow,
		RuleMeta: RuleMeta{ID: "claude-settings-allow", Priority: 100000, Enabled: true, Source: "claude-settings"},
	}
	call := toolCall("Write", "/repo/.mcp.json")
	for _, on := range []bool{true, false} {
		c := protectedClassifier(on)
		c.AddRules([]Rule{allowAll})
		got := c.Classify(call, ClassificationContext{Cwd: "/repo"})
		if on {
			assert.Equal(t, Escalate, got.Decision)
			assert.True(t, CategorizeEscalationRuleID(got.RuleID).HumanOnly())
		} else {
			assert.Equal(t, "claude-settings-allow", got.RuleID)
		}
	}
}

func TestPolicyGuard_should_KeepTheDeny_When_ADenyRuleAlsoMatches(t *testing.T) {
	t.Parallel()
	c := protectedClassifier(true)
	got := c.Classify(toolCall("Write", "/home/u/.claude/hooks/.env"), ClassificationContext{Cwd: "/repo"})
	assert.Equal(t, AutoDeny, got.Decision)
}
