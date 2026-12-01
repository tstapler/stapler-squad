package pathcomplete

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/server/services/fsops"
	"github.com/tstapler/stapler-squad/server/services/internal/svctest"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// makeDir creates a directory at the given path, failing the test on error.
func makeDir(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(path, 0755))
}

// makeFile creates an empty file at the given path, failing the test on error.
func makeFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	require.NoError(t, err)
	require.NoError(t, f.Close())
}

// newReq wraps a proto request message in a ConnectRPC Request.
func newReq[T any](msg *T) *connect.Request[T] {
	return connect.NewRequest(msg)
}

func TestListPathCompletions_BasicListing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "alpha"))
	makeDir(t, filepath.Join(dir, "beta"))
	makeFile(t, filepath.Join(dir, "file.txt"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp)

	assert.True(t, resp.Msg.BaseDirExists)
	assert.False(t, resp.Msg.Truncated)

	names := make([]string, len(resp.Msg.Entries))
	for i, e := range resp.Msg.Entries {
		names[i] = e.Name
	}
	assert.Contains(t, names, "alpha")
	assert.Contains(t, names, "beta")
	assert.Contains(t, names, "file.txt")
}

func TestListPathCompletions_FilterByPrefix(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "alpha"))
	makeDir(t, filepath.Join(dir, "apple"))
	makeDir(t, filepath.Join(dir, "beta"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: filepath.Join(dir, "al"),
	}))
	require.NoError(t, err)

	names := make([]string, len(resp.Msg.Entries))
	for i, e := range resp.Msg.Entries {
		names[i] = e.Name
	}
	assert.Equal(t, []string{"alpha"}, names)
}

func TestListPathCompletions_DirectoriesOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "subdir"))
	makeFile(t, filepath.Join(dir, "afile.txt"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix:      dir + "/",
		DirectoriesOnly: true,
	}))
	require.NoError(t, err)

	for _, e := range resp.Msg.Entries {
		assert.True(t, e.IsDirectory, "expected only directories, got file: %s", e.Name)
	}
	assert.Len(t, resp.Msg.Entries, 1)
	assert.Equal(t, "subdir", resp.Msg.Entries[0].Name)
}

func TestListPathCompletions_HiddenFilesHidden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, ".hidden"))
	makeDir(t, filepath.Join(dir, "visible"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)

	for _, e := range resp.Msg.Entries {
		assert.False(t, e.Name[0] == '.', "hidden entry %q should not appear", e.Name)
	}
}

func TestListPathCompletions_HiddenFilesShownWhenPrefixStartsWithDot(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, ".hidden"))
	makeDir(t, filepath.Join(dir, "visible"))

	svc := newUnconfinedService()
	// Use dir + "/." (not filepath.Join which would clean away the dot)
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/.",
	}))
	require.NoError(t, err)

	names := make([]string, len(resp.Msg.Entries))
	for i, e := range resp.Msg.Entries {
		names[i] = e.Name
	}
	assert.Contains(t, names, ".hidden")
	assert.NotContains(t, names, "visible") // "visible" doesn't start with "."
}

func TestListPathCompletions_PathExists(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	existingSubDir := filepath.Join(dir, "existing")
	makeDir(t, existingSubDir)

	svc := newUnconfinedService()

	// Exact path that exists.
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: existingSubDir,
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.PathExists, "pathExists should be true for existing dir")

	// Partial path that does NOT exist as a directory.
	resp, err = svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: filepath.Join(dir, "exis"),
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.PathExists, "pathExists should be false for partial path")
}

func TestListPathCompletions_NonexistentBaseDir(t *testing.T) {
	t.Parallel()
	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: "/nonexistent/path/that/does/not/exist/prefix",
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.BaseDirExists)
	assert.Empty(t, resp.Msg.Entries)
}

func TestListPathCompletions_Truncation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := 0; i < 10; i++ {
		makeDir(t, filepath.Join(dir, string(rune('a'+i))+"dir"))
	}

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
		MaxResults: 5,
	}))
	require.NoError(t, err)
	assert.Len(t, resp.Msg.Entries, 5)
	assert.True(t, resp.Msg.Truncated)
}

func TestListPathCompletions_NoTruncationUnderLimit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "adir"))
	makeDir(t, filepath.Join(dir, "bdir"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
		MaxResults: 10,
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.Truncated)
}

func TestListPathCompletions_Symlink_ToDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "realdir")
	link := filepath.Join(dir, "linkdir")
	makeDir(t, target)
	require.NoError(t, os.Symlink(target, link))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)

	var linkEntry *sessionv1.PathEntry
	for _, e := range resp.Msg.Entries {
		if e.Name == "linkdir" {
			linkEntry = e
			break
		}
	}
	require.NotNil(t, linkEntry, "symlink entry should appear in results")
	assert.True(t, linkEntry.IsDirectory, "symlink to directory should report IsDirectory=true")
}

func TestListPathCompletions_BrokenSymlink_Skipped(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	link := filepath.Join(dir, "brokenlink")
	require.NoError(t, os.Symlink("/nonexistent/target", link))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)

	for _, e := range resp.Msg.Entries {
		assert.NotEqual(t, "brokenlink", e.Name, "broken symlink should be skipped")
	}
}

func TestListPathCompletions_TildeExpansion(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: "~/",
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.BaseDirExists)
	assert.Equal(t, home, resp.Msg.BaseDir)
}

func TestListPathCompletions_TildeAlone(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	require.NoError(t, err)

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: "~",
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.BaseDirExists)
	assert.Equal(t, home, resp.Msg.BaseDir)
}

func TestListPathCompletions_MaxResultsHardCap(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for i := 0; i < 10; i++ {
		makeDir(t, filepath.Join(dir, string(rune('a'+i))+"dir"))
	}

	svc := newUnconfinedService()
	// Request more than the hard cap – should be silently clamped to 500.
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
		MaxResults: 99999,
	}))
	require.NoError(t, err)
	// Only 10 dirs exist so truncated=false; the cap just doesn't cause an error.
	assert.False(t, resp.Msg.Truncated)
	assert.Len(t, resp.Msg.Entries, 10)
}

func TestListPathCompletions_DefaultMaxResults(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// Create fewer than the default maximum (100) to verify no truncation.
	for i := 0; i < 5; i++ {
		makeDir(t, filepath.Join(dir, string(rune('a'+i))+"dir"))
	}

	svc := newUnconfinedService()
	// MaxResults=0 should default to 100.
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
		MaxResults: 0,
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.Truncated)
	assert.Len(t, resp.Msg.Entries, 5)
}

func TestListPathCompletions_Symlink_ToFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "realfile.txt")
	link := filepath.Join(dir, "linkfile")
	makeFile(t, target)
	require.NoError(t, os.Symlink(target, link))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)

	var linkEntry *sessionv1.PathEntry
	for _, e := range resp.Msg.Entries {
		if e.Name == "linkfile" {
			linkEntry = e
			break
		}
	}
	require.NotNil(t, linkEntry, "symlink to file should appear in results")
	assert.False(t, linkEntry.IsDirectory, "symlink to file should report IsDirectory=false")
}

func TestListPathCompletions_Symlink_ToFile_ExcludedByDirOnly(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "realfile.txt")
	link := filepath.Join(dir, "linkfile")
	makeFile(t, target)
	require.NoError(t, os.Symlink(target, link))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix:      dir + "/",
		DirectoriesOnly: true,
	}))
	require.NoError(t, err)

	for _, e := range resp.Msg.Entries {
		assert.NotEqual(t, "linkfile", e.Name, "file symlink should be excluded when directories_only=true")
	}
}

func TestListPathCompletions_PathExists_FileIsNotDir(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fileInDir := filepath.Join(dir, "somefile.txt")
	makeFile(t, fileInDir)

	svc := newUnconfinedService()
	// A file at the exact path is NOT a directory → pathExists should be false.
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: fileInDir,
	}))
	require.NoError(t, err)
	assert.False(t, resp.Msg.PathExists, "pathExists should be false for a file, not a directory")
}

func TestListPathCompletions_EntryPathCorrectness(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "mydir"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Entries, 1)

	entry := resp.Msg.Entries[0]
	assert.Equal(t, "mydir", entry.Name)
	// Path must be absolute and join baseDir with the entry name.
	assert.Equal(t, filepath.Join(dir, "mydir"), entry.Path)
}

func TestListPathCompletions_BaseDirInResponse(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "sub"))

	svc := newUnconfinedService()
	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	assert.Equal(t, dir, resp.Msg.BaseDir)
	assert.True(t, resp.Msg.BaseDirExists)
}

func TestListPathCompletions_ContextCancellation(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "sub"))

	// Cancel the context before calling.
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Already cancelled.

	svc := newUnconfinedService()
	_, err := svc.ListPathCompletions(ctx, newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	// With a pre-cancelled context the goroutine races with the done channel.
	// The result may be either an error (CodeDeadlineExceeded) or a valid response
	// depending on scheduling, but it must not panic.
	_ = err
}

// ---------------------------------------------------------------------------
// ListWorktrees (AC4)
// ---------------------------------------------------------------------------

func TestListWorktrees_BasicListing(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	svctest.RunGit(t, dir, "init", "-q")
	svctest.RunGit(t, dir, "commit", "--allow-empty", "-q", "-m", "init")

	svc := newUnconfinedService()
	resp, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{
		RepoPath: dir,
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.Worktrees, 1)
	assert.True(t, resp.Msg.Worktrees[0].IsMain)
}

func TestListWorktrees_NotAGitRepo(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	svc := newUnconfinedService()
	resp, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{
		RepoPath: dir,
	}))
	// Not a git repo: gracefully returns an empty list, not an error.
	require.NoError(t, err)
	assert.Empty(t, resp.Msg.Worktrees)
}

// TestListWorktrees_TimesOutOnHungGitCommand (AC4): a hung/blocking `git worktree
// list` subprocess must not block the RPC forever — it must return a bounded
// DeadlineExceeded error, matching ListPathCompletions' pathCompletionTimeout guard.
func TestListWorktrees_TimesOutOnHungGitCommand(t *testing.T) {
	// Install a fake "git" that hangs well past pathCompletionTimeout, ahead of
	// the real git on PATH. Prepend (not replace) PATH so the script's own
	// "sleep" invocation can still resolve.
	binDir := t.TempDir()
	fakeGit := filepath.Join(binDir, "git")
	require.NoError(t, os.WriteFile(fakeGit, []byte("#!/bin/sh\nsleep 30\n"), 0755))
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	svc := newUnconfinedService()

	start := time.Now()
	_, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{
		RepoPath: t.TempDir(),
	}))
	elapsed := time.Since(start)

	require.Error(t, err)
	assert.Equal(t, connect.CodeDeadlineExceeded, connect.CodeOf(err))
	// BUG-077: listWorktreesTimeout was raised from 5s to 20s to tolerate host
	// CPU contention (a genuinely-stuck subprocess doesn't resolve in
	// single-digit seconds anyway), so the bound here tracks that constant
	// plus headroom rather than a fixed pre-fix value.
	assert.Less(t, elapsed, listWorktreesTimeout+5*time.Second, "ListWorktrees should time out near listWorktreesTimeout, not hang")
}

// Unit tests for helper functions.

func TestSplitPathPrefix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input      string
		wantBase   string
		wantFilter string
	}{
		{"/home/user/proj", "/home/user", "proj"},
		{"/home/user/", "/home/user", ""},
		{"/", "/", ""},
		{"/foo", "/", "foo"},
		{"proj", ".", "proj"},
		{"", ".", ""},
	}

	for _, tc := range cases {
		base, filter := splitPathPrefix(tc.input)
		assert.Equal(t, tc.wantBase, base, "input: %q base", tc.input)
		assert.Equal(t, tc.wantFilter, filter, "input: %q filter", tc.input)
	}
}

// newReqCtx returns a background context for use in test RPC calls.
func newReqCtx(_ *testing.T) context.Context {
	return context.Background()
}

// entryNames extracts the Name field from a slice of PathEntry protos.
func entryNames(entries []*sessionv1.PathEntry) []string {
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name
	}
	return names
}

// TestListPathCompletions_CacheHit verifies that calling ListPathCompletions twice
// for the same directory returns identical entries and exercises the cache hit path
// (indirectly: the second call completes without error and returns consistent results).
func TestListPathCompletions_CacheHit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "alpha"))
	makeFile(t, filepath.Join(dir, "beta.txt"))

	svc := newUnconfinedService()

	resp1, err := svc.ListPathCompletions(newReqCtx(t), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	require.True(t, resp1.Msg.BaseDirExists)

	names1 := entryNames(resp1.Msg.Entries)

	// A new file hidden behind the original directory mtime is only visible to a re-read.
	info, err := os.Stat(dir)
	require.NoError(t, err)
	makeFile(t, filepath.Join(dir, "gamma.txt"))
	require.NoError(t, os.Chtimes(dir, info.ModTime(), info.ModTime()))

	resp2, err := svc.ListPathCompletions(newReqCtx(t), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	require.True(t, resp2.Msg.BaseDirExists)

	assert.Equal(t, names1, entryNames(resp2.Msg.Entries), "second call must be served from the cache")
}

// TestListPathCompletions_CacheMissAfterMtimeChange verifies that if the directory
// changes between two ListPathCompletions calls, the second call returns the updated
// contents (cache miss due to mtime change).
func TestListPathCompletions_CacheMissAfterMtimeChange(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	makeDir(t, filepath.Join(dir, "alpha"))

	svc := newUnconfinedService()

	resp1, err := svc.ListPathCompletions(newReqCtx(t), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	names1 := entryNames(resp1.Msg.Entries)
	assert.Contains(t, names1, "alpha")
	assert.NotContains(t, names1, "beta")

	// Modify the directory after the first call, then advance its mtime by 1 s
	// so the cache invalidation check is not sensitive to filesystem mtime resolution.
	makeDir(t, filepath.Join(dir, "beta"))
	future := time.Now().Add(time.Second)
	require.NoError(t, os.Chtimes(dir, future, future))

	resp2, err := svc.ListPathCompletions(newReqCtx(t), newReq(&sessionv1.ListPathCompletionsRequest{
		PathPrefix: dir + "/",
	}))
	require.NoError(t, err)
	names2 := entryNames(resp2.Msg.Entries)

	assert.Contains(t, names2, "alpha", "original entry should still be present")
	assert.Contains(t, names2, "beta", "new entry should appear after cache miss")
}

// ---------------------------------------------------------------------------
// ListWorktrees (PathCompletionService)
// ---------------------------------------------------------------------------

// TestListWorktrees_EmptyPath verifies that ListWorktrees with an empty
// repo_path does not return an error. When an empty path is provided,
// the implementation uses the working directory for the git command.
// The response may contain worktrees (if the cwd is a git repo) or be empty —
// both are valid; the important invariant is no error.
func TestListWorktrees_EmptyPath(t *testing.T) {
	t.Parallel()
	svc := newUnconfinedService()

	resp, err := svc.ListWorktrees(context.Background(), connect.NewRequest(&sessionv1.ListWorktreesRequest{
		RepoPath: "",
	}))

	require.NoError(t, err)
	require.NotNil(t, resp)
	// Response may or may not contain worktrees depending on the cwd; no error is the invariant.
}

// TestListWorktrees_NonGitPath verifies that ListWorktrees returns an empty
// list (not an error) when the given path is not a git repository.
func TestListWorktrees_NonGitPath(t *testing.T) {
	t.Parallel()
	svc := newUnconfinedService()

	resp, err := svc.ListWorktrees(context.Background(), connect.NewRequest(&sessionv1.ListWorktreesRequest{
		RepoPath: t.TempDir(),
	}))

	require.NoError(t, err)
	require.NotNil(t, resp)
	assert.Empty(t, resp.Msg.Worktrees)
}

// newUnconfinedService lets behaviour tests use temp dirs; confinement has its own tests.
func newUnconfinedService() *PathCompletionService {
	svc := NewPathCompletionService()
	svc.SetBrowsePolicy(fsops.BrowsePolicy{Home: "/"})
	return svc
}

func TestPathPickers_ShouldWithholdEntries_When_OutsideBrowsableAreas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "child"), 0o750); err != nil {
		t.Fatal(err)
	}
	svc := NewPathCompletionService()
	svc.SetBrowsePolicy(fsops.BrowsePolicy{Home: t.TempDir()})

	resp, err := svc.ListPathCompletions(context.Background(), newReq(&sessionv1.ListPathCompletionsRequest{PathPrefix: dir + "/"}))
	if err != nil {
		t.Fatal(err)
	}
	if n := len(resp.Msg.Entries); n != 0 || !resp.Msg.PathExists || !resp.Msg.BaseDirExists {
		t.Errorf("entries=%d pathExists=%v baseDirExists=%v, want 0 true true", n, resp.Msg.PathExists, resp.Msg.BaseDirExists)
	}
}

func initRepo(t *testing.T, dir string) {
	t.Helper()
	svctest.RunGit(t, dir, "init", "-q")
	svctest.RunGit(t, dir, "commit", "--allow-empty", "-q", "-m", "init")
}

func TestListWorktrees_ShouldSayWhy_When_RepoIsOutsideBrowsableAreas(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	initRepo(t, dir)
	svc := NewPathCompletionService()
	svc.SetBrowsePolicy(fsops.BrowsePolicy{Home: t.TempDir()})

	_, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{RepoPath: dir}))

	require.Error(t, err)
	assert.Equal(t, connect.CodePermissionDenied, connect.CodeOf(err))
	assert.Contains(t, err.Error(), "home directory")
}

// A ".." after a link leads somewhere other than the cleaned text suggests; the list
// must be judged, and run, by where the path really is.
func TestListWorktrees_ShouldNotRun_When_PathGoesUpThroughALink(t *testing.T) {
	t.Parallel()
	home, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(outside, "inner"), 0o750))
	secret := filepath.Join(outside, "secretrepo")
	require.NoError(t, os.Mkdir(secret, 0o750))
	initRepo(t, secret)
	require.NoError(t, os.Symlink(filepath.Join(outside, "inner"), filepath.Join(home, "link")))
	svc := NewPathCompletionService()
	svc.SetBrowsePolicy(fsops.BrowsePolicy{Home: home})

	resp, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{
		RepoPath: home + "/link/../secretrepo",
	}))

	if err == nil {
		assert.Empty(t, resp.Msg.Worktrees)
	}
}

func TestListWorktrees_ShouldListTheResolvedRepo_When_PathIsALinkInsideHome(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	repo := filepath.Join(home, "repo")
	require.NoError(t, os.Mkdir(repo, 0o750))
	initRepo(t, repo)
	require.NoError(t, os.Symlink(repo, filepath.Join(home, "alias")))
	svc := NewPathCompletionService()
	svc.SetBrowsePolicy(fsops.BrowsePolicy{Home: home})

	resp, err := svc.ListWorktrees(context.Background(), newReq(&sessionv1.ListWorktreesRequest{RepoPath: filepath.Join(home, "alias")}))

	require.NoError(t, err)
	require.Len(t, resp.Msg.Worktrees, 1)
}
