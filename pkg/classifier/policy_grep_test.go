package classifier

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Not parallel: it relocates the home, app and Claude directories through the environment.
func TestPolicyGuard_should_HoldAGrep_When_ItsRootHoldsACredentialFile(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	outside, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	app, claude := filepath.Join(home, "state"), filepath.Join(outside, "claude")
	t.Setenv("HOME", home)
	t.Setenv("STAPLER_SQUAD_TEST_DIR", app)
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	write := func(parts ...string) {
		full := filepath.Join(parts...)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o700))
		require.NoError(t, os.WriteFile(full, []byte("x"), 0o600))
	}
	write(home, ".claude", ".credentials.json")
	write(home, ".claude", "projects", "p", "notes.md")
	write(home, ".claude.json")
	write(home, ".stapler-squad", "workspaces", "h", "sessions.db")
	write(home, ".stapler-squad", "instances", "i", "auth", "local-api-token")
	write(home, ".stapler-squad", "logs", "a.log")
	write(home, ".config", "stapler-squad", "service.env")
	write(app, "passkeys.json")
	write(claude, ".claude.json")
	write(home, "code", "repo", "config.json")
	require.NoError(t, os.Symlink(filepath.Join(home, ".claude"), filepath.Join(home, "code", "repo", "link")))

	write(home, ".stapler-squad", "notes.txt")
	// A credential file that is itself a link into another tree.
	write(outside, "vault", "secret")
	require.NoError(t, os.Symlink(filepath.Join(outside, "vault", "secret"), filepath.Join(home, ".stapler-squad", "service.env")))

	c := protectedClassifier(true)
	held := func(cwd string, input map[string]interface{}) bool {
		call := PermissionRequestPayload{ToolName: "Grep", ToolInput: input}
		return c.Classify(call, ClassificationContext{Cwd: cwd}).RuleID == RuleIDPolicyInput
	}
	repo := filepath.Join(home, "code", "repo")
	in := func(p, glob string) map[string]interface{} {
		return map[string]interface{}{"pattern": "token", "path": p, "glob": glob}
	}

	for _, root := range []string{
		home, "~/.claude", "~/.stapler-squad", "~/.stapler-squad/workspaces/h", "~/.stapler-squad/instances",
		"~/.config/stapler-squad", "~/.config", app, claude, "/", "../..", filepath.Join(repo, "link"),
	} {
		assert.True(t, held(repo, in(root, "")), root)
	}
	assert.True(t, held(home, map[string]interface{}{"pattern": "token"}), "no path searches cwd")
	for _, root := range []string{repo, "~/.claude/projects", "~/.stapler-squad/logs", filepath.Join(home, "absent")} {
		assert.False(t, held(repo, in(root, "")), root)
	}
	assert.False(t, held(repo, map[string]interface{}{"pattern": "token"}), "no path, ordinary cwd")

	assert.True(t, held(repo, in(filepath.Join(outside, "vault"), "")), "linked credential file")
	assert.True(t, held(repo, in(home, ".claude.json")), "the Claude state file beside ~/.claude")
	assert.True(t, held(repo, in("~/.stapler-squad", "local-api-token")), "auth directory")
	assert.False(t, held(repo, in("~/.stapler-squad", "*.txt")), "ordinary file in a store")

	stateFile := filepath.Join(home, ".claude.json")
	for label, p := range map[string]string{
		"bare tilde": "~", "padded tilde": " ~ ", "padded root": "  " + home + "\t",
		"padded credential file": " " + stateFile + " ", "whitespace only": "  ",
	} {
		cwd := repo
		if label == "whitespace only" {
			cwd = home
		}
		assert.True(t, held(cwd, in(p, "")), label)
	}
	read := PermissionRequestPayload{ToolName: "Read", ToolInput: map[string]interface{}{"file_path": stateFile + " "}}
	assert.Equal(t, RuleIDPolicyInput, c.Classify(read, ClassificationContext{Cwd: repo}).RuleID, "padded Read")

	for glob, want := range map[string]bool{
		"*.md": false, "*.{go,ts}": false, "**/*.md": false, "*.log, *.md": false,
		"*.json": true, "*.{md,json}": true, "*.json,*.md": true, "*.md *.json": true, "projects/**": true, "!*.md": true, "[": true,
	} {
		assert.Equal(t, want, held(repo, in("~/.claude", glob)), "glob %q", glob)
	}
}
