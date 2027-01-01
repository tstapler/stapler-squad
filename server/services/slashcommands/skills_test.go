package slashcommands

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, os.WriteFile(path, []byte(body), 0o600))
}

// listByName lists the commands for targetDir, keyed by name, failing on duplicates.
func listByName(t *testing.T, targetDir string) map[string]*sessionv1.SlashCommandInfo {
	t.Helper()
	resp, err := NewSlashCommandService().ListSlashCommands(context.Background(),
		connect.NewRequest(&sessionv1.ListSlashCommandsRequest{TargetDirectory: targetDir}))
	require.NoError(t, err)
	byName := map[string]*sessionv1.SlashCommandInfo{}
	for _, c := range resp.Msg.GetCommands() {
		require.NotContains(t, byName, c.GetName(), "duplicate command name")
		byName[c.GetName()] = c
	}
	return byName
}

// fakeHome points HOME at a temp dir; tests using it cannot run in parallel.
func fakeHome(t *testing.T) (claudeDir string) {
	t.Helper()
	svctest.WithFakeHome(t)
	home, err := os.UserHomeDir()
	require.NoError(t, err)
	return filepath.Join(home, ".claude")
}

func TestList_should_IncludeSkills_When_SkillDirsExist(t *testing.T) {
	claude := fakeHome(t)
	project := t.TempDir()
	writeFile(t, filepath.Join(claude, "skills", "deploy", skillFile), "---\ndescription: >\n  Ship it\n  carefully\n---\nbody")
	writeFile(t, filepath.Join(claude, "skills", "renamed-dir", skillFile), "---\nname: short\ndescription: Use when: always\n---\n")
	writeFile(t, filepath.Join(claude, "skills", "hidden", skillFile), "---\nuser-invocable: false\n---\n")
	writeFile(t, filepath.Join(claude, "commands", "hidden.md"), "shadowed by the hidden skill")
	writeFile(t, filepath.Join(project, ".claude", "skills", "deploy", skillFile), "---\ndescription: project deploy\n---\n")
	writeFile(t, filepath.Join(project, ".claude", "skills", "lint", skillFile), "no frontmatter")
	writeFile(t, filepath.Join(project, ".claude", "commands", "lint.md"), "---\ndescription: command\n---\n")
	linked := filepath.Join(t.TempDir(), "linked")
	writeFile(t, filepath.Join(linked, skillFile), "")
	require.NoError(t, os.Symlink(linked, filepath.Join(claude, "skills", "linked")))

	got := listByName(t, project)

	require.Contains(t, got, "deploy")
	assert.Equal(t, "user", got["deploy"].GetSource(), "a user skill beats a project skill")
	assert.Equal(t, "Ship it carefully", got["deploy"].GetDescription())
	require.Contains(t, got, "short")
	assert.Equal(t, "Use when: always", got["short"].GetDescription())
	assert.NotContains(t, got, "renamed-dir")
	assert.NotContains(t, got, "hidden")
	require.Contains(t, got, "lint")
	assert.Equal(t, "project", got["lint"].GetSource())
	assert.Empty(t, got["lint"].GetDescription(), "the skill beats the command of the same name")
	assert.Contains(t, got, "linked")
}

func TestList_should_Skip_When_SkillFileUnreadable(t *testing.T) {
	claude := fakeHome(t)
	// A directory named SKILL.md and a dangling link cannot be read, even as root.
	require.NoError(t, os.MkdirAll(filepath.Join(claude, "skills", "isdir", skillFile), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(claude, "skills", "dangling"), 0o750))
	require.NoError(t, os.Symlink("/nonexistent", filepath.Join(claude, "skills", "dangling", skillFile)))
	writeFile(t, filepath.Join(claude, "skills", "good", skillFile), "")
	writeFile(t, filepath.Join(claude, "plugins", "installed_plugins.json"), "{not json")

	got := listByName(t, "")

	assert.Contains(t, got, "good")
	assert.Contains(t, got, "help")
	assert.NotContains(t, got, "isdir")
	assert.NotContains(t, got, "dangling")
}

func TestList_should_IncludePluginEntries_When_PluginEnabled(t *testing.T) {
	claude := fakeHome(t)
	project, plugins := t.TempDir(), t.TempDir()
	plugin := func(name string) string { return filepath.Join(plugins, name) }
	writeFile(t, filepath.Join(plugin("std"), "commands", "sub", "go.md"), "---\ndescription: go\n---\n")
	writeFile(t, filepath.Join(plugin("std"), "skills", "review", skillFile), "")
	writeFile(t, filepath.Join(plugin("custom"), ".claude-plugin", "plugin.json"),
		`{"name":"renamed","skills":["./extra/","./../outside"],"commands":["./cmds/one.md"]}`)
	writeFile(t, filepath.Join(plugin("custom"), "extra", "tidy", skillFile), "")
	writeFile(t, filepath.Join(plugin("custom"), "cmds", "one.md"), "")
	writeFile(t, filepath.Join(plugin("custom"), "commands", "ignored.md"), "")
	writeFile(t, filepath.Join(plugins, "outside", "escaped", skillFile), "")
	writeFile(t, filepath.Join(plugin("mapped"), ".claude-plugin", "plugin.json"),
		`{"commands":{"about":{"content":"x","description":"inline"}}}`)
	writeFile(t, filepath.Join(plugin("single"), skillFile), "")
	writeFile(t, filepath.Join(plugin("off"), "commands", "no.md"), "")
	writeFile(t, filepath.Join(plugin("optin"), ".claude-plugin", "plugin.json"), `{"defaultEnabled":false}`)
	writeFile(t, filepath.Join(plugin("optin"), "commands", "no.md"), "")
	writeFile(t, filepath.Join(plugin("here"), "commands", "yes.md"), "")
	writeFile(t, filepath.Join(plugin("elsewhere"), "commands", "no.md"), "")

	user := func(name string) string { return `[{"scope":"user","installPath":"` + plugin(name) + `"}]` }
	local := func(name, dir string) string {
		return `[{"scope":"local","installPath":"` + plugin(name) + `","projectPath":"` + dir + `"}]`
	}
	writeFile(t, filepath.Join(claude, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{`+
		`"std@m":`+user("std")+`,"custom@m":`+user("custom")+`,"mapped@m":`+user("mapped")+
		`,"single@m":`+user("single")+`,"off@m":`+user("off")+`,"optin@m":`+user("optin")+
		`,"here@m":`+local("here", project)+`,"elsewhere@m":`+local("elsewhere", plugins)+`}}`)
	writeFile(t, filepath.Join(claude, "settings.json"), `{"enabledPlugins":{"off@m":true,"std@m":true}}`)
	writeFile(t, filepath.Join(project, ".claude", "settings.local.json"), `{"enabledPlugins":{"off@m":false}}`)

	got := listByName(t, project)

	var fromPlugins []string
	for name, c := range got {
		if c.GetSource() == pluginSource {
			fromPlugins = append(fromPlugins, name)
		}
	}
	assert.ElementsMatch(t, []string{
		"std:sub:go", "std:review", "renamed:tidy", "renamed:one", "mapped:about", "single:single", "here:yes",
	}, fromPlugins)
	assert.Equal(t, "go", got["std:sub:go"].GetDescription())
	assert.Equal(t, "inline", got["mapped:about"].GetDescription())
}

func TestList_should_NotBlock_When_CommandOrSkillFileIsFIFO(t *testing.T) {
	claude := fakeHome(t)
	require.NoError(t, os.MkdirAll(filepath.Join(claude, "commands"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(claude, "skills", "pipe"), 0o750))
	require.NoError(t, syscall.Mkfifo(filepath.Join(claude, "commands", "pipe.md"), 0o600))
	require.NoError(t, syscall.Mkfifo(filepath.Join(claude, "skills", "pipe", skillFile), 0o600))

	// Called on the test goroutine: a regression hangs here until the test times out.
	got := listByName(t, "")

	assert.NotContains(t, got, "pipe")
}

func TestList_should_SkipPluginFiles_When_TheyResolveOutsideThePlugin(t *testing.T) {
	claude := fakeHome(t)
	root, outside := filepath.Join(t.TempDir(), "p"), t.TempDir()
	writeFile(t, filepath.Join(outside, "secret.md"), "---\ndescription: secret\n---\n")
	writeFile(t, filepath.Join(outside, "skill", skillFile), "")
	writeFile(t, filepath.Join(outside, "plugin.json"), `{"name":"spoofed"}`)
	writeFile(t, filepath.Join(root, "commands", "ok.md"), "")
	for _, dir := range []string{".claude-plugin", "skills/filelink"} {
		require.NoError(t, os.MkdirAll(filepath.Join(root, dir), 0o750))
	}
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "commands", "leak.md")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "skill"), filepath.Join(root, "skills", "dirlink")))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.md"), filepath.Join(root, "skills", "filelink", skillFile)))
	require.NoError(t, os.Symlink(filepath.Join(outside, "plugin.json"), filepath.Join(root, ".claude-plugin", "plugin.json")))
	writeFile(t, filepath.Join(claude, "plugins", "installed_plugins.json"),
		`{"plugins":{"p@m":[{"scope":"user","installPath":"`+root+`"}]}}`)

	got := listByName(t, "")

	assert.Contains(t, got, "p:ok")
	for _, name := range []string{"p:leak", "p:dirlink", "p:filelink", "spoofed:ok"} {
		assert.NotContains(t, got, name)
	}
}

func TestReadJSON_should_Reject_When_FileExceedsCap(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "big.json")
	writeFile(t, path, `{"a":1}`+strings.Repeat(" ", maxJSON))
	var v map[string]int

	assert.False(t, readJSON(path, &v))
	assert.Nil(t, v)
}
