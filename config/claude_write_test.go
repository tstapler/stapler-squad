package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// editorFixture is a home directory holding .claude, plus a directory outside that home.
type editorFixture struct {
	home, claude, outside string
	mgr                   *ClaudeConfigManager
}

func newEditorFixture(t *testing.T) editorFixture {
	t.Helper()
	f := editorFixture{home: t.TempDir(), outside: t.TempDir()}
	f.claude = filepath.Join(f.home, ".claude")
	for _, d := range []string{f.claude, filepath.Join(f.home, "dotfiles"), filepath.Join(f.home, ".ssh")} {
		require.NoError(t, os.MkdirAll(d, 0o750))
	}
	f.mgr = &ClaudeConfigManager{claudeDir: f.claude, home: f.home}
	return f
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(b)
}

func TestUpdateConfig_ShouldNotFollowLinksAtItsTempOrBackupNames(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	other := filepath.Join(f.outside, "other")
	writeFile(t, other, "other")
	writeFile(t, filepath.Join(f.claude, "CLAUDE.md"), "old")
	require.NoError(t, os.Symlink(other, filepath.Join(f.claude, "CLAUDE.md.tmp")))
	require.NoError(t, os.Symlink(other, filepath.Join(f.claude, "CLAUDE.md.bak")))

	require.NoError(t, f.mgr.UpdateConfig("CLAUDE.md", "new"))

	assert.Equal(t, "other", readFile(t, other))
	assert.Equal(t, "new", readFile(t, filepath.Join(f.claude, "CLAUDE.md")))
	assert.Equal(t, "old", readFile(t, filepath.Join(f.claude, "CLAUDE.md.bak")))
	for _, name := range []string{"CLAUDE.md", "CLAUDE.md.bak"} {
		info, err := os.Lstat(filepath.Join(f.claude, name))
		require.NoError(t, err)
		assert.True(t, info.Mode().IsRegular(), name)
	}
}

func TestEditableFiles_ShouldExcludeAnotherNameForAHiddenFile(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	hidden := filepath.Join(f.claude, ".credentials.json")
	writeFile(t, hidden, "{}")
	require.NoError(t, os.Link(hidden, filepath.Join(f.claude, "hard.json")))
	require.NoError(t, os.Link(hidden, filepath.Join(f.home, "dotfiles", "plain.json")))
	require.NoError(t, os.Symlink(filepath.Join(f.home, "dotfiles", "plain.json"), filepath.Join(f.claude, "soft.json")))

	for _, name := range []string{"hard.json", "soft.json"} {
		_, err := f.mgr.GetConfig(name)
		assert.Truef(t, errors.Is(err, ErrInvalidConfig), "GetConfig(%s) = %v", name, err)
	}
	listed, err := f.mgr.ListConfigs()
	require.NoError(t, err)
	assert.Empty(t, listed)
}

func TestUpdateConfig_ShouldWriteThroughALinkedFile(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	target := filepath.Join(f.home, "dotfiles", "claude.md")
	writeFile(t, target, "old")
	link := filepath.Join(f.claude, "CLAUDE.md")
	require.NoError(t, os.Symlink(target, link))

	require.NoError(t, f.mgr.UpdateConfig("CLAUDE.md", "new"))

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link stays a link")
	assert.Equal(t, "new", readFile(t, target))
	assert.Equal(t, "old", readFile(t, link+".bak"))
	targetInfo, err := os.Stat(target)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o644), targetInfo.Mode().Perm())
}

func TestUpdateConfig_ShouldRefuseALinkToAPlaceItMayNotWrite(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	targets := map[string]string{
		"outside.md": filepath.Join(f.outside, "file"),
		"keys.md":    filepath.Join(f.home, ".ssh", "config"),
		"dangling":   filepath.Join(f.home, "dotfiles", "missing"),
	}
	for name, target := range targets {
		if name != "dangling" {
			writeFile(t, target, "keep")
		}
		require.NoError(t, os.Symlink(target, filepath.Join(f.claude, name)))
	}

	for name, target := range targets {
		err := f.mgr.UpdateConfig(name, "new")
		assert.Truef(t, errors.Is(err, ErrInvalidConfig), "UpdateConfig(%s) = %v", name, err)
		if name != "dangling" {
			assert.Equal(t, "keep", readFile(t, target), name)
		} else {
			assert.NoFileExists(t, target)
		}
	}
}
