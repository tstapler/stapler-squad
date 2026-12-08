//go:build !windows

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A link that appears after the name was resolved, or after it was looked at, never lets the
// read reach what the link leads to. Each case is one interleaving of the swapping tests, forced.
func TestEditTarget_ShouldNotReadThroughALinkThatAppearsWhileTheFileIsJudged(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		// swap puts a link where something judged was, and returns what undoes it.
		swap  func(t *testing.T, f editorFixture, ok string) (undo func())
		again bool // undo after judging, and swap again between the look at the name and the open
	}{
		"the file, then again at the open": {linkFileToToken, true},
		"the directory above it":           {linkDirectoryToCredentials, false},
		"the dotfiles root":                {linkRootOutside, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEditorFixture(t)
			ok := raceFixture(t, f)
			var undo func()
			f.mgr.resolved = func() { undo = tc.swap(t, f, ok) }

			_, target, err := f.mgr.resolveTarget("x.md")
			require.NotNil(t, undo, "the swap never ran")
			if err != nil {
				return // refused while judging
			}
			if tc.again {
				undo()
				target.between = func(step int) {
					if step == 0 {
						tc.swap(t, f, ok)
					}
				}
			}
			content, _, err := target.read()

			assert.Error(t, err)
			assert.NotContains(t, string(content), "TOKEN")
		})
	}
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
