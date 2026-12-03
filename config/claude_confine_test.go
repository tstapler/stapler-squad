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

	"github.com/tstapler/stapler-squad/pkg/credfiles"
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

// judged resolves name and returns the target, to be changed before it is used.
func judged(t *testing.T, f editorFixture, name string) editTarget {
	t.Helper()
	_, target, err := f.mgr.resolveTarget(name)
	require.NoError(t, err)
	return target
}

// Each guard on the open has a case that only it catches.
func TestEditTargetRead_ShouldRefuseWhatIsNotTheJudgedFileAtTheJudgedName(t *testing.T) {
	t.Parallel()
	t.Run("a link, even to the same file", func(t *testing.T) {
		t.Parallel()
		f := newEditorFixture(t)
		ok := filepath.Join(f.home, "dotfiles", "ok.md")
		writeFile(t, ok, "fine")
		require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
		target := judged(t, f, "x.md")
		require.NoError(t, os.Rename(ok, ok+".real"))
		require.NoError(t, os.Symlink("ok.md.real", ok)) // relative: the root follows it, only the open flags refuse it

		_, _, err := target.read()

		assert.Error(t, err)
	})
	t.Run("another file", func(t *testing.T) {
		t.Parallel()
		f := newEditorFixture(t)
		ok, other := filepath.Join(f.home, "dotfiles", "ok.md"), filepath.Join(f.home, "dotfiles", "other.md")
		writeFile(t, ok, "fine")
		writeFile(t, other, "OTHER")
		require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
		target := judged(t, f, "x.md")
		require.NoError(t, os.Rename(ok, ok+".kept"))
		require.NoError(t, os.Rename(other, ok))

		_, _, err := target.read()

		assert.ErrorIs(t, err, ErrInvalidConfig)
	})
	t.Run("a directory above it replaced by a link out", func(t *testing.T) {
		t.Parallel()
		f := newEditorFixture(t)
		sub := filepath.Join(f.home, "dotfiles", "sub")
		require.NoError(t, os.MkdirAll(sub, 0o750))
		writeFile(t, filepath.Join(sub, "ok.md"), "fine")
		writeFile(t, filepath.Join(f.outside, "ok.md"), "SECRET")
		require.NoError(t, os.Symlink(filepath.Join(sub, "ok.md"), filepath.Join(f.claude, "x.md")))
		target := judged(t, f, "x.md")
		require.NoError(t, os.Rename(sub, sub+".real"))
		require.NoError(t, os.Symlink(f.outside, sub))

		content, _, err := target.read()

		assert.Error(t, err)
		assert.NotContains(t, string(content), "SECRET")
	})
	t.Run("the credential file it became a name of", func(t *testing.T) {
		t.Parallel()
		f := newEditorFixture(t)
		idk := filepath.Join(f.home, ".ssh", "idk")
		writeFile(t, idk, "CRED")
		ok := filepath.Join(f.home, "dotfiles", "ok.md")
		writeFile(t, ok, "fine")
		require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
		require.True(t, f.mgr.credentials().Ready(20*time.Second))
		target := judged(t, f, "x.md")
		require.NoError(t, os.Remove(ok))
		require.NoError(t, os.Link(idk, ok))
		require.NoError(t, os.Remove(ok)) // the credential file has one name again when it is looked at
		require.NoError(t, os.Link(idk, ok))
		info, err := os.Stat(ok)
		require.NoError(t, err)
		target.info = info // the judgement was taken on the same inode, as the race allows

		content, _, err := target.read()

		assert.ErrorIs(t, err, ErrInvalidConfig)
		assert.NotContains(t, string(content), "CRED")
	})
}

// What is judged is what is read, listed and saved, whichever way the judged file or the
// directory above it is swapped, over thousands of attempts.
func TestClaudeConfigManager_ShouldNeverUseWhatTheJudgedFileOrItsDirectoryWasSwappedFor(t *testing.T) {
	t.Parallel()
	for name, setup := range map[string]func(t *testing.T, f editorFixture, ok string) (swap func(i int), forbidden string){
		"a link to a credential file kept in the same root": func(t *testing.T, f editorFixture, ok string) (func(int), string) {
			other := filepath.Join(f.home, "dotfiles", ".config", "gh", "hosts.yml")
			require.NoError(t, os.MkdirAll(filepath.Dir(other), 0o750))
			writeFile(t, other, "TOKEN")
			return func(i int) {
				_ = os.Remove(ok)
				if i%2 == 0 {
					rel, _ := filepath.Rel(filepath.Dir(ok), other) // relative, so the root would follow it
					_ = os.Symlink(rel, ok)
				} else {
					_ = os.WriteFile(ok, []byte("fine"), 0o600)
				}
			}, "TOKEN"
		},
		"a hard link to a credential file": func(t *testing.T, f editorFixture, ok string) (func(int), string) {
			idk := filepath.Join(f.home, ".ssh", "idk")
			writeFile(t, idk, "CRED")
			require.True(t, f.mgr.credentials().Ready(20*time.Second))
			return func(i int) {
				_ = os.Remove(ok)
				if i%2 == 0 {
					_ = os.Link(idk, ok)
				} else {
					_ = os.WriteFile(ok, []byte("fine"), 0o600)
				}
			}, "CRED"
		},
		"the directory above it replaced by a link out of the root": func(t *testing.T, f editorFixture, ok string) (func(int), string) {
			writeFile(t, filepath.Join(f.outside, "ok.md"), "SECRET")
			return flipDirectory(t, f, filepath.Dir(ok)), "SECRET"
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEditorFixture(t)
			sub := filepath.Join(f.home, "dotfiles", "sub")
			require.NoError(t, os.MkdirAll(sub, 0o750))
			ok := filepath.Join(sub, "ok.md")
			writeFile(t, ok, "fine")
			require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
			swap, forbidden := setup(t, f, ok)
			var stop atomic.Bool
			done := make(chan struct{})
			go func() {
				defer close(done)
				for i := 0; !stop.Load(); i++ {
					swap(i)
				}
			}()
			defer func() { stop.Store(true); <-done }()

			for i := 0; i < 2500; i++ {
				if got, err := f.mgr.GetConfig("x.md"); err == nil {
					require.NotContains(t, got.Content, forbidden, "read, iteration %d", i)
				}
				if i%25 == 0 {
					listed, err := f.mgr.ListConfigs()
					require.NoError(t, err)
					for _, c := range listed {
						require.NotContains(t, c.Content, forbidden, "list, iteration %d", i)
					}
					_ = f.mgr.UpdateConfig("x.md", "written")
				}
			}
			stop.Store(true)
			<-done
			for _, path := range []string{filepath.Join(f.claude, "x.md.bak"), filepath.Join(f.outside, "ok.md"), filepath.Join(f.home, ".ssh", "idk")} {
				if b, err := os.ReadFile(path); err == nil && filepath.Base(path) != "idk" && filepath.Base(path) != "ok.md" {
					require.NotContains(t, string(b), forbidden, path)
				}
			}
			if b, err := os.ReadFile(filepath.Join(f.outside, "ok.md")); err == nil {
				require.Equal(t, "SECRET", string(b), "a file outside the root was written")
			}
			if b, err := os.ReadFile(filepath.Join(f.home, ".ssh", "idk")); err == nil {
				require.Equal(t, "CRED", string(b), "the credential file was written")
			}
		})
	}
}

// flipDirectory swaps sub between the real directory and a link to the outside directory.
func flipDirectory(t *testing.T, f editorFixture, sub string) func(int) {
	t.Helper()
	real := sub + ".real"
	var linked bool
	return func(int) {
		if linked {
			_ = os.Remove(sub)
			_ = os.Rename(real, sub)
		} else if os.Rename(sub, real) == nil {
			_ = os.Symlink(f.outside, sub)
		}
		linked = !linked
	}
}

// While the credential files are not known, an open file is also checked around the open: it
// has one name, that name is it, and it still has one name afterwards.
func TestEditTargetRead_ShouldKeepOneNameAroundTheOpenWhileTheCredentialFilesAreUnknown(t *testing.T) {
	t.Parallel()
	for name, flip := range map[string]struct {
		step int
		do   func(t *testing.T, f editorFixture, ok string)
	}{
		"the name now is another file": {1, func(t *testing.T, f editorFixture, ok string) {
			require.NoError(t, os.Remove(ok))
			require.NoError(t, os.Link(filepath.Join(f.home, ".ssh", "idk"), ok))
		}},
		"the file gains a name in a credential directory": {2, func(t *testing.T, f editorFixture, ok string) {
			require.NoError(t, os.Link(ok, filepath.Join(f.home, ".ssh", "copy")))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newEditorFixture(t)
			writeFile(t, filepath.Join(f.home, ".ssh", "idk"), "CRED")
			gate := make(chan struct{})
			defer close(gate)
			f.mgr.creds = credfiles.LoadWith(f.home, credfiles.Options{Gate: gate}, ".claude")
			f.mgr.credsOnce.Do(func() {})
			ok := filepath.Join(f.home, "dotfiles", "ok.md")
			writeFile(t, ok, "fine")
			require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))
			target := judged(t, f, "x.md")
			target.between = func(step int) {
				if step == flip.step {
					flip.do(t, f, ok)
				}
			}

			_, _, err := target.read()

			assert.ErrorIs(t, err, ErrInvalidConfig)
		})
	}
}

// The first request that finds the credential files unknown waits a bounded time for them,
// before the lock; the ones after it do not, and are judged by the link-count rule meanwhile.
func TestClaudeConfigManager_ShouldLetOnlyTheFirstRequestWaitForTheCredentialWalk(t *testing.T) {
	t.Parallel()
	f := newEditorFixture(t)
	gate := make(chan struct{})
	defer close(gate)
	f.mgr.creds = credfiles.LoadWith(f.home, credfiles.Options{Gate: gate}, ".claude")
	f.mgr.credsOnce.Do(func() {})
	ok := filepath.Join(f.home, "dotfiles", "ok.md")
	writeFile(t, ok, "fine")
	require.NoError(t, os.Symlink(ok, filepath.Join(f.claude, "x.md")))

	start := time.Now()
	_, err := f.mgr.GetConfig("x.md")
	first := time.Since(start)
	start = time.Now()
	_, err2 := f.mgr.GetConfig("x.md")
	second := time.Since(start)

	require.NoError(t, err)
	require.NoError(t, err2)
	assert.GreaterOrEqual(t, first, credentialWait-200*time.Millisecond, "the first request must give the walk its moment")
	assert.Less(t, first, credentialWait+3*time.Second, "and no more than that")
	assert.Less(t, second, credentialWait/2, "later requests must not pay it again")
}
