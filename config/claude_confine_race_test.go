//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A link that appears after the name was resolved never has what it leads to judged under
// that name. Each case is one interleaving of the swapping tests, forced.
func TestEditTarget_ShouldRefuseALinkThatAppearsWhileTheFileIsJudged(t *testing.T) {
	t.Parallel()
	for name, swap := range map[string]func(t *testing.T, f editorFixture, ok string) (undo func()){
		"the file":               linkFileToToken,
		"the directory above it": linkDirectoryToCredentials,
		"the dotfiles root":      linkRootOutside,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEditorFixture(t)
			ok := raceFixture(t, f)
			swapped := false
			f.mgr.resolved = func() {
				swap(t, f, ok)
				swapped = true
			}

			_, _, err := f.mgr.resolveTarget("x.md")

			require.True(t, swapped, "the swap never ran")
			assert.ErrorIs(t, err, ErrInvalidConfig)
		})
	}
}

// A link made after the name was looked at is followed by the open when it stays in the
// directory, and what that opened is not the judged file.
func TestEditTargetRead_ShouldRefuseALinkThatAppearsBeforeTheOpen(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	ok := raceFixture(t, f)
	writeFile(t, filepath.Join(filepath.Dir(ok), ".env"), "TOKEN")
	target := judged(t, f, "x.md")
	swapped := false
	target.between = func(step int) {
		if step == 0 {
			linkInPlaceOf(t, ok, ".env")
			swapped = true
		}
	}

	content, _, err := target.read()

	require.True(t, swapped, "the swap never ran")
	assert.ErrorIs(t, err, ErrInvalidConfig)
	assert.NotContains(t, string(content), "TOKEN")
}

// A ~/.claude that is a link to elsewhere in home is walked from home, so a directory on the
// way to it that is swapped for a link is not followed.
func TestEditTarget_ShouldRefuseASwappedDirectoryAboveALinkedClaudeDir(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	real := filepath.Join(f.home, "cfg", "claude")
	for path, content := range map[string]string{
		filepath.Join(real, "x.md"):                "fine",
		filepath.Join(f.outside, "claude", "x.md"): "TOKEN",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		writeFile(t, path, content)
	}
	require.NoError(t, os.Remove(f.claude))
	require.NoError(t, os.Symlink(real, f.claude))
	_, err := f.mgr.GetConfig("x.md")
	require.NoError(t, err, "the linked claudeDir is usable before the swap")
	swapped := false
	f.mgr.resolved = func() {
		linkInPlaceOf(t, filepath.Dir(real), f.outside)
		swapped = true
	}

	_, _, err = f.mgr.resolveTarget("x.md")

	require.True(t, swapped, "the swap never ran")
	assert.ErrorIs(t, err, ErrInvalidConfig)
}

// A save goes into the directory that was checked, whatever takes its name before the rename.
func TestEditTargetWrite_ShouldStayInTheDirectoryItChecked(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	ok := raceFixture(t, f)
	target := judged(t, f, "x.md")
	target.between = func(step int) {
		if step == 0 {
			linkDirectoryToCredentials(t, f, ok)
		}
	}

	require.NoError(t, target.write([]byte("written"), 0o600))

	assert.Equal(t, "TOKEN", readFile(t, filepath.Join(f.home, "dotfiles", ".config", "gh", "ok.md")))
	assert.Equal(t, "written", readFile(t, filepath.Join(f.home, "dotfiles", "sub.real", "ok.md")))
}

// raceFixture links ~/.claude/x.md to dotfiles/sub/ok.md, beside credential files of the
// same dotfiles root, and returns the linked file.
func raceFixture(t *testing.T, f editorFixture) string {
	t.Helper()
	ok := filepath.Join(f.home, "dotfiles", "sub", "ok.md")
	for path, content := range map[string]string{
		ok: "fine",
		filepath.Join(f.home, "dotfiles", ".config", "gh", "hosts.yml"): "TOKEN",
		filepath.Join(f.home, "dotfiles", ".config", "gh", "ok.md"):     "TOKEN",
		filepath.Join(f.outside, "sub", "ok.md"):                        "TOKEN",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		writeFile(t, path, content)
	}
	require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
	return ok
}

// linkInPlaceOf moves path aside and puts a link to dest there.
func linkInPlaceOf(t *testing.T, path, dest string) (undo func()) {
	t.Helper()
	require.NoError(t, os.Rename(path, path+".real"))
	require.NoError(t, os.Symlink(dest, path))
	return func() {
		require.NoError(t, os.Remove(path))
		require.NoError(t, os.Rename(path+".real", path))
	}
}

func linkFileToToken(t *testing.T, _ editorFixture, ok string) func() {
	t.Helper()
	return linkInPlaceOf(t, ok, filepath.Join("..", ".config", "gh", "hosts.yml"))
}

func linkDirectoryToCredentials(t *testing.T, _ editorFixture, ok string) func() {
	t.Helper()
	return linkInPlaceOf(t, filepath.Dir(ok), filepath.Join(".config", "gh"))
}

func linkRootOutside(t *testing.T, f editorFixture, _ string) func() {
	t.Helper()
	return linkInPlaceOf(t, filepath.Join(f.home, "dotfiles"), f.outside)
}
