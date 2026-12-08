package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The editor must not offer another name for any sensitive file in home or ~/.ssh.
func TestEditableFiles_ShouldExcludeAnotherNameForSensitiveFilesInHome(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	writeFile(t, filepath.Join(f.home, ".claude.json"), "{}")
	writeFile(t, filepath.Join(f.home, ".ssh", "id_rsa"), "key")
	require.NoError(t, os.Link(filepath.Join(f.home, ".claude.json"), filepath.Join(f.claude, "state.json")))
	require.NoError(t, os.Link(filepath.Join(f.home, ".ssh", "id_rsa"), filepath.Join(f.claude, "key.md")))
	require.NoError(t, os.Symlink(filepath.Join(f.home, ".ssh", "id_rsa"), filepath.Join(f.claude, "keylink.md")))
	writeFile(t, filepath.Join(f.claude, "ok.md"), "fine")

	for _, name := range []string{"state.json", "key.md", "keylink.md"} {
		_, err := f.mgr.GetConfig(name)
		assert.Truef(t, errors.Is(err, ErrInvalidConfig), "GetConfig(%s) = %v", name, err)
	}
	listed, err := f.mgr.ListConfigs()
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "ok.md", listed[0].Name)
}

// A link is written through only when its target is a regular file in a dotfiles
// root under the configured home (or in claudeDir itself).
func TestUpdateConfig_ShouldWriteThroughLinksOnlyIntoDotfilesRoots(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	for _, d := range []string{"dotfiles/.claude", "dotfiles/.git", "notes", ".dotfiles"} {
		require.NoError(t, os.MkdirAll(filepath.Join(f.home, d), 0o750))
	}
	targets := map[string]string{ // link name -> target, in order of the expectations below
		"ok-dotfiles.md": filepath.Join(f.home, "dotfiles", ".claude", "CLAUDE.md"),
		"ok-hidden.md":   filepath.Join(f.home, ".dotfiles", "agents.md"),
		"notes.md":       filepath.Join(f.home, "notes", "todo.md"),
		"gitdir.md":      filepath.Join(f.home, "dotfiles", ".git", "config.md"),
	}
	for name, target := range targets {
		writeFile(t, target, "old")
		require.NoError(t, os.Symlink(target, filepath.Join(f.claude, name)))
	}

	for _, name := range []string{"ok-dotfiles.md", "ok-hidden.md"} {
		require.NoErrorf(t, f.mgr.UpdateConfig(name, "new"), name)
		assert.Equal(t, "new", readFile(t, targets[name]), name)
	}
	for _, name := range []string{"notes.md", "gitdir.md"} {
		err := f.mgr.UpdateConfig(name, "new")
		assert.Truef(t, errors.Is(err, ErrInvalidConfig), "UpdateConfig(%s) = %v", name, err)
		assert.Equal(t, "old", readFile(t, targets[name]), name)
	}
}

// The home directory is configured, not taken to be claudeDir's parent.
func TestUpdateConfig_ShouldNotTakeTheParentOfClaudeDirForHome(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	target := filepath.Join(f.home, "dotfiles", "claude.md")
	writeFile(t, target, "old")
	require.NoError(t, os.Symlink(target, filepath.Join(f.claude, "CLAUDE.md")))

	elsewhere := &ClaudeConfigManager{claudeDir: f.claude, home: t.TempDir()}
	err := elsewhere.UpdateConfig("CLAUDE.md", "new")
	assert.True(t, errors.Is(err, ErrInvalidConfig), "%v", err)

	unset := &ClaudeConfigManager{claudeDir: f.claude}
	err = unset.UpdateConfig("CLAUDE.md", "new")
	assert.True(t, errors.Is(err, ErrInvalidConfig), "%v", err)
	assert.Equal(t, "old", readFile(t, target))
}
