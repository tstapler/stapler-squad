//go:build !windows

package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// flipLink points link at a and b in turn, atomically, until stop is set.
func flipLink(link, a, b string, stop *atomic.Bool, done chan<- struct{}) {
	defer close(done)
	tmp := link + ".flip"
	for i := 0; !stop.Load(); i++ {
		target := a
		if i%2 == 1 {
			target = b
		}
		_ = os.Remove(tmp)
		if os.Symlink(target, tmp) == nil {
			_ = os.Rename(tmp, link)
		}
	}
}

// The file that is read or written is the one that was judged, whatever happens to the
// link between the judging and the use.
func TestClaudeConfigManager_ShouldNeverReadOrWriteThroughALinkSwappedAfterTheCheck(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	allowed := filepath.Join(f.home, "dotfiles", "ok.md")
	secret := filepath.Join(f.outside, "secret.txt")
	writeFile(t, allowed, "fine")
	writeFile(t, secret, "SECRET")
	link := filepath.Join(f.claude, "x.md")
	require.NoError(t, os.Symlink(allowed, link))
	var stop atomic.Bool
	done := make(chan struct{})
	go flipLink(link, allowed, secret, &stop, done)
	defer func() { stop.Store(true); <-done }()

	for i := 0; i < 3000; i++ {
		if got, err := f.mgr.GetConfig("x.md"); err == nil {
			require.NotContains(t, got.Content, "SECRET", "iteration %d", i)
		}
		if i%10 == 0 {
			_ = f.mgr.UpdateConfig("x.md", "written")
			require.Equal(t, "SECRET", readFile(t, secret), "iteration %d", i)
		}
	}
	listed, err := f.mgr.ListConfigs()
	require.NoError(t, err)
	for _, c := range listed {
		assert.NotContains(t, c.Content, "SECRET")
	}
}

// What a dotfiles manager keeps for credential locations stays closed, whatever the link to it is called.
func TestClaudeConfigManager_ShouldRefuseCredentialFilesKeptAsInHomeInADotfilesRoot(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	for i, rel := range []string{
		"dotfiles/.config/gh/hosts.yml", "dotfiles/.config/op/config", "dotfiles/.docker/config.json",
		"dotfiles/gh/.config/gh/hosts.yml", "dotfiles/.config/git/credentials", "dotfiles/.config/containers/auth.json",
	} {
		target := filepath.Join(f.home, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		writeFile(t, target, "token")
		require.NoError(t, os.Symlink(target, filepath.Join(f.claude, "l-"+strconv.Itoa(i)+".md")))
	}
	entries, err := os.ReadDir(f.claude)
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for _, e := range entries {
		_, getErr := f.mgr.GetConfig(e.Name())
		assert.Truef(t, errors.Is(getErr, ErrInvalidConfig), "GetConfig(%s) = %v", e.Name(), getErr)
		assert.Truef(t, errors.Is(f.mgr.UpdateConfig(e.Name(), "x"), ErrInvalidConfig), "UpdateConfig(%s)", e.Name())
	}
	listed, err := f.mgr.ListConfigs()
	require.NoError(t, err)
	assert.Empty(t, listed)
}

// Inside ~/.claude only the files the editor lists are reachable: not the transcripts under
// projects/, not hidden directories, not anything nested.
func TestClaudeConfigManager_ShouldOnlyReachTopLevelVisibleFilesOfClaudeDir(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	for _, rel := range []string{".mcp-auth/token.txt", "projects/p/t.jsonl", "agents/a.md", ".hidden/x.md"} {
		target := filepath.Join(f.claude, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		writeFile(t, target, "private")
		require.NoError(t, os.Symlink(target, filepath.Join(f.claude, "l-"+filepath.Base(filepath.Dir(target))+".md")))
	}
	writeFile(t, filepath.Join(f.claude, "CLAUDE.md"), "fine")

	listed, err := f.mgr.ListConfigs()
	require.NoError(t, err)
	require.Len(t, listed, 1)
	assert.Equal(t, "CLAUDE.md", listed[0].Name)
	for _, name := range []string{"l-.mcp-auth.md", "l-p.md", "l-agents.md", "l-.hidden.md"} {
		_, getErr := f.mgr.GetConfig(name)
		assert.Truef(t, errors.Is(getErr, ErrInvalidConfig) || errors.Is(getErr, ErrConfigNotFound), "GetConfig(%s) = %v", name, getErr)
	}
}

// A file with another name is refused until the credential directories have been read, and
// then judged by identity; no call waits for the read.
func TestClaudeConfigManager_ShouldNotWaitForTheCredentialDirectoriesToBeRead(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	for i := 0; i < 2000; i++ {
		writeFile(t, filepath.Join(f.home, ".ssh", "f"+string(rune('a'+i%26))+time.Duration(i).String()), "x")
	}
	writeFile(t, filepath.Join(f.home, "notes.txt"), "fine")
	require.NoError(t, os.Link(filepath.Join(f.home, "notes.txt"), filepath.Join(f.claude, "multi.md")))

	require.Eventually(t, func() bool {
		start := time.Now()
		_, err := f.mgr.GetConfig("multi.md")
		require.Less(t, time.Since(start), 2*time.Second, "a call waited for the walk")
		if err != nil {
			require.ErrorIs(t, err, ErrInvalidConfig)
		}
		return err == nil
	}, 20*time.Second, 20*time.Millisecond, "the file was never allowed once the walk was done")
}
