//go:build !windows

package fsops

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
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

// A hard link to any file of a credential or state directory is that file, however large
// or deep the directory is and wherever it sits in the order.
func TestBrowsePolicy_ShouldFindHardLinksWhateverTheSizeDepthOrPlaceOfTheFile(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	require.NoError(t, os.MkdirAll(root, 0o750))
	big := filepath.Join(home, ".aws")
	require.NoError(t, os.MkdirAll(big, 0o750))
	for i := 0; i < 5200; i++ {
		require.NoError(t, os.WriteFile(filepath.Join(big, "f"+strconv.Itoa(i)), nil, 0o600))
	}
	deep := filepath.Join(home, ".gnupg", "a", "b", "c", "d", "e", "f", "g", "h", "i")
	require.NoError(t, os.MkdirAll(deep, 0o750))
	targets := map[string]string{
		"last":       filepath.Join(big, "f5199"),
		"deep":       filepath.Join(deep, "key"),
		"state":      filepath.Join(home, ".stapler-squad", "config.json"),
		"git":        filepath.Join(home, ".config", "git", "credentials"),
		"state-deep": filepath.Join(home, ".stapler-squad", "a", "b", "c", "d", "e", "f", "state.json"),
		"state-logs": filepath.Join(home, ".stapler-squad", "instances", "x", "workspaces", "h", "logs", "l.log"),
	}
	for _, target := range targets {
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0o750))
		require.NoError(t, os.WriteFile(target, []byte("x"), 0o600))
	}
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.txt"), []byte("x"), 0o600))
	for name, target := range targets {
		require.NoError(t, os.Link(target, filepath.Join(root, "copy-"+name)))
	}
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}.withReadyWalk()

	for name := range targets {
		refused(t, policy, filepath.Join(root, "copy-"+name))
	}
	allowed(t, policy, filepath.Join(root, "ok.txt"))
}

// A session worktree below the state directory is user content: it stays browsable as a root, and
// the state directory's own files are what counts as state.
func TestBrowsePolicy_ShouldKeepWorktreesBelowTheStateDirectoryBrowsable(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	worktree := filepath.Join(home, ".stapler-squad", "worktrees", "s1")
	require.NoError(t, os.MkdirAll(worktree, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "main.go"), []byte("x"), 0o600))
	require.NoError(t, os.Link(filepath.Join(worktree, "main.go"), filepath.Join(worktree, "main-copy.go")))
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{worktree} }}.withReadyWalk()

	allowed(t, policy, filepath.Join(worktree, "main.go"))
	allowed(t, policy, filepath.Join(worktree, "main-copy.go"))
}

// The files of the credential directories are learned again once the cache entry changes
// or expires; a file added deeper in them is noticed after staticTTL at the latest.
func TestHomeStatics_ShouldRevalidateByDirectoryIdentityModTimeAndAge(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	info, err := os.Stat(dir)
	require.NoError(t, err)
	home := entry{path: dir, info: info}
	cred := entry{path: dir, info: info}
	fresh := func() *homeStatics {
		return &homeStatics{at: time.Now(), home: info, dirs: []entry{cred}}
	}

	assert.True(t, fresh().validFor(home, []entry{cred}), "unchanged")

	old := fresh()
	old.at = time.Now().Add(-2 * staticTTL)
	assert.False(t, old.validFor(home, []entry{cred}), "expired")

	other := t.TempDir()
	otherInfo, err := os.Stat(other)
	require.NoError(t, err)
	assert.False(t, fresh().validFor(home, []entry{{path: other, info: otherInfo}}), "another directory")
	assert.False(t, fresh().validFor(home, nil), "a credential directory gone")

	touched := fresh()
	later := time.Now().Add(time.Hour)
	require.NoError(t, os.Chtimes(dir, later, later))
	changed, err := os.Stat(dir)
	require.NoError(t, err)
	assert.False(t, touched.validFor(home, []entry{{path: dir, info: changed}}), "modified")
}

// Opening a file whose name is flipped between a regular file and a FIFO never waits and
// never yields the FIFO (the flags are what keep the open from blocking after the check).
func TestOpenRegularIn_ShouldNeverWaitOnAFifoSwappedInAfterTheCheck(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	t.Cleanup(func() { _ = root.Close() })
	name := filepath.Join(dir, "f")
	require.NoError(t, os.WriteFile(name, []byte("x"), 0o600))
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			if os.Remove(name) == nil && syscall.Mkfifo(name, 0o600) == nil {
				_ = os.Remove(name)
			}
			_ = os.WriteFile(name, []byte("x"), 0o600)
		}
	}()
	defer func() { stop.Store(true); <-done }()

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := 0; i < 3000; i++ {
			f, err := OpenRegularIn(root, "f")
			if err == nil {
				info, statErr := f.Stat()
				assert.NoError(t, statErr)
				assert.True(t, info.Mode().IsRegular(), "a FIFO was returned")
				_ = f.Close()
			}
		}
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("an open waited on a FIFO")
	}
}

// The same for a directory name flipped between a directory and a FIFO.
func TestListedDirOpen_ShouldNeverWaitOnAFifoSwappedInAfterTheDecision(t *testing.T) {
	t.Parallel()
	policy, root, _ := rootedFixture(t)
	name := filepath.Join(root, "dir")
	listed, err := policy.Listing(name)
	require.NoError(t, err)
	var stop atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			if os.Rename(name, name+".moved") != nil {
				continue
			}
			if syscall.Mkfifo(name, 0o600) == nil {
				_ = os.Remove(name)
			}
			_ = os.Rename(name+".moved", name)
		}
	}()
	defer func() { stop.Store(true); <-done }()

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := 0; i < 3000; i++ {
			if f, err := listed.Open(); err == nil {
				_ = f.Close()
			}
		}
	}()
	select {
	case <-finished:
	case <-time.After(20 * time.Second):
		t.Fatal("an open waited on a FIFO")
	}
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

func TestMediaTreesFor_ShouldRefuseNamesThatAreNotOneDirectoryName(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", ".", "..", "a/b", `a\b`} {
		assert.Emptyf(t, mediaTreesFor(name), "%q", name)
	}
	assert.Equal(t, []string{"/run/media/me", "/media/me"}, mediaTreesFor("me"))
}

// Session worktrees kept below the state directory are projects, not credential directories:
// only true secrets are hidden there, as in any project, while a credential dot-directory
// keeps every credential-looking name closed.
func TestBrowsePolicy_ShouldNotApplyTheCredentialTierToSessionWorktrees(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home := filepath.Join(base, "home")
	state := filepath.Join(home, ".stapler-squad")
	trees := []string{
		filepath.Join(state, "worktrees", "s1"),
		filepath.Join(state, "workspaces", "h", "worktrees", "s2"),
		filepath.Join(state, "instances", "i", "worktrees", "s3"),
		filepath.Join(home, ".config", "app"),
	}
	names := []string{"credentials.go", "credentials_test.go", "kubeconfig.go", "server.pem", "testdata.key", "keystore.jks", ".envrc", "credentials/x.go"}
	for _, tree := range trees {
		for _, n := range names {
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(tree, n)), 0o750))
			require.NoError(t, os.WriteFile(filepath.Join(tree, n), []byte("x"), 0o600))
		}
		require.NoError(t, os.WriteFile(filepath.Join(tree, ".env"), []byte("x"), 0o600))
	}
	policy := BrowsePolicy{Home: home, Roots: func() []string { return trees }}

	for _, tree := range trees[:3] {
		listed, err := policy.Listing(tree)
		require.NoError(t, err)
		for _, n := range names {
			allowed(t, policy, filepath.Join(tree, n))
			assert.Truef(t, listed.Show(strings.Split(n, "/")[0]), "%s is hidden in %s", n, tree)
		}
		refused(t, policy, filepath.Join(tree, ".env"))
	}
	for _, n := range names {
		refused(t, policy, filepath.Join(trees[3], n))
	}
}

// A listing hides a hard link to a credential file, as a path to it is refused.
func TestBrowsePolicyListing_ShouldHideHardLinksToCredentialFiles(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".aws"), 0o750))
	require.NoError(t, os.MkdirAll(root, 0o750))
	token := filepath.Join(home, ".aws", "token")
	require.NoError(t, os.WriteFile(token, []byte("x"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.txt"), []byte("x"), 0o600))
	require.NoError(t, os.Link(token, filepath.Join(root, "copy")))
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}.withReadyWalk()

	listed, err := policy.Listing(root)
	require.NoError(t, err)

	refused(t, policy, filepath.Join(root, "copy"))
	assert.False(t, listed.Show("copy"))
	assert.True(t, listed.Show("ok.txt"))
}

// withReadyWalk makes the policy wait for the credential walk, so every answer is exact.
func (p BrowsePolicy) withReadyWalk() BrowsePolicy {
	p.newFiles = func(roots, state []string) *credfiles.Files {
		files := credfiles.StartFiles(roots, state, credfiles.Options{})
		files.Ready(30 * time.Second)
		return files
	}
	return p
}

// A package store makes every file of a tree have several names. While the credential
// directories are still being read, its listing stays whole; a hard link to a credential file
// stays closed before, during and after.
func TestBrowsePolicy_ShouldListAWholeTreeOfLinkedFilesWhileTheWalkIsPending(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	store, modules := filepath.Join(root, ".store"), filepath.Join(root, "node_modules")
	for _, d := range []string{filepath.Join(home, ".aws"), store, modules} {
		require.NoError(t, os.MkdirAll(d, 0o750))
	}
	token := filepath.Join(home, ".aws", "token")
	require.NoError(t, os.WriteFile(token, []byte("x"), 0o600))
	require.NoError(t, os.Link(token, filepath.Join(root, "cred-copy")))
	const files = 20000
	for i := 0; i < files; i++ {
		name := "f" + strconv.Itoa(i)
		require.NoError(t, os.WriteFile(filepath.Join(store, name), nil, 0o600))
		require.NoError(t, os.Link(filepath.Join(store, name), filepath.Join(modules, name)))
	}
	gate := make(chan struct{})
	var walk *credfiles.Files
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}
	policy.newFiles = func(roots, state []string) *credfiles.Files {
		walk = credfiles.StartFiles(roots, state, credfiles.Options{Gate: gate})
		return walk
	}

	listed, err := policy.Listing(modules)
	require.NoError(t, err)
	shown := 0
	for i := 0; i < files; i++ {
		if listed.Show("f" + strconv.Itoa(i)) {
			shown++
		}
	}
	assert.Equal(t, files, shown, "the listing lost entries while the walk was pending")
	refused(t, policy, filepath.Join(root, "cred-copy"))
	refused(t, policy, filepath.Join(modules, "f0")) // could be a link: refused until known

	close(gate)
	require.True(t, walk.Ready(60*time.Second))
	allowed(t, policy, filepath.Join(modules, "f0"))
	refused(t, policy, filepath.Join(root, "cred-copy"))
	rootListed, err := policy.Listing(root)
	require.NoError(t, err)
	assert.False(t, rootListed.Show("cred-copy"))
	assert.True(t, rootListed.Show("node_modules"))
}

// The file that is opened is judged again by identity, so a credential file that has one
// name when it is looked at (a name made or removed meanwhile) is still refused.
func TestBrowsedPathOpenFile_ShouldRefuseTheCredentialFileUnderAnyNameOrLinkCount(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".ssh"), 0o750))
	require.NoError(t, os.MkdirAll(root, 0o750))
	idk := filepath.Join(home, ".ssh", "idk")
	require.NoError(t, os.WriteFile(idk, []byte("CRED"), 0o600))
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}.withReadyWalk()
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.md"), []byte("fine"), 0o600))
	decided, err := policy.Resolve(filepath.Join(root, "ok.md"))
	require.NoError(t, err)

	// The judged name now is the credential file itself, with one name: no link count to see.
	require.NoError(t, os.Remove(filepath.Join(root, "ok.md")))
	require.NoError(t, os.Rename(idk, filepath.Join(root, "ok.md")))
	info, err := os.Stat(filepath.Join(root, "ok.md"))
	require.NoError(t, err)
	decided.info = info // as when the judgement itself saw the same inode

	f, _, err := decided.OpenFile()
	if f != nil {
		_ = f.Close()
	}

	assert.ErrorIs(t, err, ErrNotBrowsable)
}

// The first open after the walk starts gives it a bounded moment; the ones after do not wait again.
func TestBrowsedPathOpenFile_ShouldLetOnlyTheFirstOpenWaitForTheCredentialWalk(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	home, root := filepath.Join(base, "home"), filepath.Join(base, "project")
	require.NoError(t, os.MkdirAll(filepath.Join(home, ".aws"), 0o750))
	require.NoError(t, os.MkdirAll(root, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ok.txt"), []byte("x"), 0o600))
	gate := make(chan struct{})
	defer close(gate)
	policy := BrowsePolicy{Home: home, Roots: func() []string { return []string{root} }}
	policy.newFiles = func(roots, state []string) *credfiles.Files {
		return credfiles.StartFiles(roots, state, credfiles.Options{Gate: gate})
	}
	decided, err := policy.Resolve(filepath.Join(root, "ok.txt"))
	require.NoError(t, err)

	open := func() time.Duration {
		start := time.Now()
		f, _, openErr := decided.OpenFile()
		require.NoError(t, openErr)
		_ = f.Close()
		return time.Since(start)
	}
	first, second := open(), open()

	assert.GreaterOrEqual(t, first, openWait-200*time.Millisecond, "the first open must give the walk its moment")
	assert.Less(t, first, openWait+3*time.Second, "and no more than that")
	assert.Less(t, second, openWait/2, "later opens must not pay it again")
}
