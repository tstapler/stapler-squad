//go:build !windows

package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/pkg/credfiles"
)

// promptly fails the test when f does not return promptly: opening a FIFO waits for a writer.
func promptly[T any](t *testing.T, f func() T) T {
	t.Helper()
	done := make(chan T, 1)
	go func() { done <- f() }()
	select {
	case v := <-done:
		return v
	case <-time.After(3 * time.Second):
		t.Fatal("the open did not return")
		panic("unreachable")
	}
}

func replaceWithFifo(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.Rename(path, path+".moved"))
	require.NoError(t, syscall.Mkfifo(path, 0o600))
}

func TestListedDirOpen_ShouldRefuseWhatTookTheDirectorysPlace(t *testing.T) {
	t.Parallel()
	for name, swap := range map[string]func(t *testing.T, dir string){
		"a FIFO": replaceWithFifo,
		"another directory": func(t *testing.T, dir string) {
			require.NoError(t, os.Rename(dir, dir+".moved"))
			require.NoError(t, os.Mkdir(dir, 0o750))
		},
		"a link to another directory": func(t *testing.T, dir string) {
			require.NoError(t, os.Rename(dir, dir+".moved"))
			require.NoError(t, os.Symlink(filepath.Join(filepath.Dir(dir), "other"), dir))
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			policy, root, _ := rootedFixture(t)
			listed, err := policy.Listing(filepath.Join(root, "dir"))
			require.NoError(t, err)

			swap(t, filepath.Join(root, "dir"))

			f, err := promptly(t, func() openResult { f, err := listed.Open(); return openResult{f, err} }).unpack()
			if f != nil {
				_ = f.Close()
			}
			assert.Error(t, err)
			assert.Nil(t, f)
		})
	}
}

func TestListedDirOpen_ShouldRefuseAnotherDirectoryAtTheSameName(t *testing.T) {
	t.Parallel()
	policy, root, _ := rootedFixture(t)
	listed, err := policy.Listing(filepath.Join(root, "dir"))
	require.NoError(t, err)
	require.NoError(t, os.Rename(filepath.Join(root, "dir"), filepath.Join(root, "dir.moved")))
	require.NoError(t, os.Mkdir(filepath.Join(root, "dir"), 0o750))

	_, err = listed.Open()

	assert.ErrorIs(t, err, ErrChanged)
}

func TestListedDir_ShouldNotOpenAFileAsADirectory(t *testing.T) {
	t.Parallel()
	policy, root, _ := rootedFixture(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))

	for _, path := range []string{filepath.Join(root, "dir", "f.txt"), filepath.Join(root, "pipe")} {
		listed, err := policy.Listing(path)
		require.NoError(t, err)
		assert.False(t, listed.IsDir(), path)
		_, err = promptly(t, func() openResult { f, err := listed.Open(); return openResult{f, err} }).unpack()
		assert.ErrorIs(t, err, ErrNotDir, path)
	}
}

func TestBrowsedPathOpenFile_ShouldNotWaitOnAFifo(t *testing.T) {
	t.Parallel()
	policy, root, _ := rootedFixture(t)
	require.NoError(t, syscall.Mkfifo(filepath.Join(root, "pipe"), 0o600))

	named, err := policy.Resolve(filepath.Join(root, "pipe"))
	require.NoError(t, err)
	_, _, openErr := promptly(t, func() openFileResult { f, i, err := named.OpenFile(); return openFileResult{f, i, err} }).unpack()
	assert.ErrorIs(t, openErr, ErrNotRegular, "decided as a FIFO")

	decided, err := policy.Resolve(filepath.Join(root, "dir", "f.txt"))
	require.NoError(t, err)
	replaceWithFifo(t, filepath.Join(root, "dir", "f.txt"))
	_, _, openErr = promptly(t, func() openFileResult { f, i, err := decided.OpenFile(); return openFileResult{f, i, err} }).unpack()
	assert.Error(t, openErr, "swapped for a FIFO after the decision")
}

type openResult struct {
	f   *os.File
	err error
}

func (r openResult) unpack() (*os.File, error) { return r.f, r.err }

type openFileResult struct {
	f    *os.File
	info os.FileInfo
	err  error
}

func (r openFileResult) unpack() (*os.File, os.FileInfo, error) { return r.f, r.info, r.err }

// One large credential directory must not use up the budget of the ones after it.
func TestBrowsePolicy_ShouldFindHardLinksToFilesOfLaterCredentialDirsAfterALargeOne(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	profile := filepath.Join(home, ".config", "google-chrome", "Default")
	require.NoError(t, os.MkdirAll(profile, 0o750))
	for i := 0; i < credfiles.DefaultWalk.PerDir+200; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(profile, "cache-"+strconv.Itoa(i)), nil, 0o600))
	}
	logins := filepath.Join(home, ".mozilla", "firefox", "p", "logins.json")
	require.NoError(t, os.MkdirAll(filepath.Dir(logins), 0o750))
	require.NoError(t, os.WriteFile(logins, []byte("x"), 0o600))
	root := filepath.Join(base, "project")
	require.NoError(t, os.MkdirAll(root, 0o750))
	require.NoError(t, os.Link(logins, filepath.Join(root, "copy.json")))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.txt"), []byte("x"), 0o600))
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}

	refused(t, policy, filepath.Join(root, "copy.json"))
	allowed(t, policy, filepath.Join(root, "ok.txt"))
}

func TestBrowsePolicy_ShouldAcceptRemovableMediaOfTheUserButNotOtherSystemDirs(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	for _, d := range []string{"home", "run/media/me/disk", "run/media/other/disk", "run/user/1000/app", "mnt/data", "mnt/foreign"} {
		require.NoError(t, os.MkdirAll(filepath.Join(base, d), 0o750))
	}
	for name, target := range map[string]string{
		"disk": "run/media/me/disk", "theirs": "run/media/other/disk", "runtime": "run/user/1000/app", "data": "mnt/data",
	} {
		require.NoError(t, os.Symlink(filepath.Join(base, target), filepath.Join(home, name)))
	}
	policy := BrowsePolicy{
		Home:   home,
		system: []string{filepath.Join(base, "run")},
		media:  []string{filepath.Join(base, "run", "media", "me")},
		owned:  func(os.FileInfo) bool { return false }, // a file system without Unix owners
	}

	allowed(t, policy, filepath.Join(home, "disk", "f.txt"))
	refused(t, policy, filepath.Join(home, "theirs", "f.txt"))
	refused(t, policy, filepath.Join(home, "runtime", "f.txt"))
	refused(t, policy, filepath.Join(home, "data", "f.txt")) // /mnt is the real one here, and not this test's
}

func TestBrowsePolicy_ShouldAcceptTheExtraRootsOfTheOwnerButNotSystemDirs(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	disk := filepath.Join(base, "disk")
	require.NoError(t, os.MkdirAll(disk, 0o750))
	policy := BrowsePolicy{
		Home:       filepath.Join(base, "home"),
		ExtraRoots: func() []string { return []string{disk, "/etc"} },
	}
	require.NoError(t, os.MkdirAll(policy.Home, 0o750))

	allowed(t, policy, filepath.Join(disk, "f.txt"))
	refused(t, policy, "/etc/hostname")
}

func TestBrowsePolicy_ShouldReadExtraRootsFromTheEnvironmentByDefault(t *testing.T) {
	disk := t.TempDir()
	t.Setenv(extraRootsEnv, disk+string(os.PathListSeparator))
	assert.Equal(t, []string{disk}, envExtraRoots())
}

func TestSystemLists_ShouldCoverVarSubtreesAndVolumes(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"/var/log", "/var/lib", "/var/spool", "/var/mail", "/var/run", "/var/lock", "/var/cache", "/var/db", "/var/root"} {
		assert.Contains(t, systemTrees, want)
	}
	for _, want := range []string{"/Volumes", "/var", "/var/tmp", "/mnt", "/media", "/Users", "/home", "/"} {
		assert.Contains(t, sharedDirs, want)
	}
}

// A session whose root is a dot-directory of home still keeps the credential locations in it closed.
func TestBrowsePolicy_ShouldApplyTheCredentialListInsideADotDirectoryRoot(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	config := filepath.Join(home, ".config")
	for _, f := range []string{".config/gh/hosts.yml", ".config/google-chrome/Default/Cookies", ".config/nvim/init.lua", ".config/credentials"} {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(home, f)), 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(home, f), []byte("x"), 0o600))
	}
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{config} }}

	allowed(t, policy, filepath.Join(config, "nvim", "init.lua"))
	refused(t, policy, filepath.Join(config, "gh", "hosts.yml"))
	refused(t, policy, filepath.Join(config, "google-chrome", "Default", "Cookies"))
	refused(t, policy, filepath.Join(config, "credentials"))
	listed, err := policy.Listing(config)
	require.NoError(t, err)
	assert.True(t, listed.Show("nvim"))
	for _, hidden := range []string{"gh", "google-chrome", "credentials"} {
		assert.False(t, listed.Show(hidden), hidden)
	}
}

// A credential directory made after a request is known to the next one.
func TestBrowsePolicy_ShouldKnowCredentialDirectoriesCreatedAfterAnEarlierRequest(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	gh := filepath.Join(home, ".config", "gh")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".config", "other"), 0o750))
	var roots []string
	policy := BrowsePolicy{Home: home, Roots: func() []string { return roots }}
	refused(t, policy, filepath.Join(home, ".config", "other", "x")) // fills what is cached

	require.NoError(t, os.MkdirAll(gh, 0o750))
	roots = []string{gh}

	refused(t, policy, filepath.Join(gh, "hosts.yml"))
}

// What was learned about a credential directory is dropped when another directory
// takes its place, even one that looks the same by modification time.
func TestBrowsePolicy_ShouldNotReuseWhatItKnewOfAReplacedCredentialDirectory(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	aws := filepath.Join(home, ".aws")
	require.NoError(t, os.MkdirAll(aws, 0o750))
	require.NoError(t, os.MkdirAll(root, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(aws, "old"), []byte("x"), 0o600))
	require.NoError(t, os.Link(filepath.Join(aws, "old"), filepath.Join(root, "copy-old")))
	past := time.Now().Add(-time.Hour)
	require.NoError(t, os.Chtimes(aws, past, past))
	require.NoError(t, os.Chtimes(home, past, past))
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}
	refused(t, policy, filepath.Join(root, "copy-old")) // walks and remembers the files of .aws

	require.NoError(t, os.Rename(aws, aws+".old"))
	require.NoError(t, os.Mkdir(aws, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(aws, "new"), []byte("y"), 0o600))
	require.NoError(t, os.Link(filepath.Join(aws, "new"), filepath.Join(root, "copy-new")))
	require.NoError(t, os.Chtimes(aws, past, past))
	require.NoError(t, os.Chtimes(home, past, past))

	refused(t, policy, filepath.Join(root, "copy-new"))
}

func TestBrowsePolicy_ShouldRefuseUnusablePathsWithoutAnError(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	policy := BrowsePolicy{Home: home}
	for name, path := range map[string]string{
		"a NUL byte":      filepath.Join(home, "a\x00b"),
		"a long name":     filepath.Join(home, strings.Repeat("n", 300), "f"),
		"a long path":     "/" + strings.Repeat("d/", 3000) + "f",
		"a name too long": filepath.Join(home, "code", strings.Repeat("n", 5000)),
	} {
		_, err := policy.Resolve(path)
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s: %v", name, err)
		_, err = policy.Listing(path)
		assert.Truef(t, errors.Is(err, ErrNotBrowsable), "%s listing: %v", name, err)
	}
}
