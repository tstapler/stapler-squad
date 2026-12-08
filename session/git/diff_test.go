package git

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/tstapler/stapler-squad/executor/safeexec"
)

// TestGitWorktreeDiff_ModifiedTrackedFile_ReturnsAddedAndRemovedLines verifies that
// changing the content of a file already committed in the base commit shows up as
// both added and removed lines (a content replacement), exercising the
// baseFiles-and-disk-both-exist-but-differ path in diffOneFile.
func TestGitWorktreeDiff_ModifiedTrackedFile_ReturnsAddedAndRemovedLines(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	wt, _, err := NewGitWorktree(repoDir, "test-diff-modified")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	defer func() { _ = wt.Cleanup() }()

	readmePath := filepath.Join(wt.GetWorktreePath(), "README.md")
	require.NoError(t, os.WriteFile(readmePath, []byte("# Test\n\nModified content.\n"), 0644))

	stats := wt.Diff()
	require.NoError(t, stats.Error)
	assert.Greater(t, stats.Added, 0, "modifying a tracked file must produce added lines")
	assert.Greater(t, stats.Removed, 0, "modifying a tracked file must produce removed lines")
	assert.Contains(t, stats.Content, "README.md")
}

// TestGitWorktreeDiff_StaleBaseCommitSHA_ClearsCacheAndReturnsEmptyStats verifies that
// a cached baseCommitSHA which no longer resolves to a real commit object (e.g. after
// a rebase or gc rewrote history) is cleared so the next call re-resolves it, rather
// than surfacing as an error — the go-git equivalent of the old subprocess
// implementation's "unable to read" stderr match.
func TestGitWorktreeDiff_StaleBaseCommitSHA_ClearsCacheAndReturnsEmptyStats(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	wt, _, err := NewGitWorktree(repoDir, "test-diff-stale-base")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	defer func() { _ = wt.Cleanup() }()

	require.NotEmpty(t, wt.baseCommitSHA)
	// A syntactically valid but nonexistent commit hash — never written to the
	// object database by anything in this test.
	wt.baseCommitSHA = "0123456789abcdef0123456789abcdef01234567"

	stats := wt.Diff()
	require.NoError(t, stats.Error, "an unreadable cached base SHA must not surface as an error")
	assert.True(t, stats.IsEmpty())
	assert.Empty(t, wt.baseCommitSHA, "Diff() must clear the stale cached SHA so the next call re-resolves it")
}

// TestGitWorktreeDiff_NotAGitRepo_ReturnsEmptyStatsNoError verifies the common,
// expected case of a session directory with no .git at all: Diff() must return
// empty stats without an error (no log/error-spam for a routine non-git session).
func TestGitWorktreeDiff_NotAGitRepo_ReturnsEmptyStatsNoError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	wt := NewGitWorktreeFromStorage(dir, dir, "test-not-a-repo", "main", "")
	require.NotNil(t, wt)

	stats := wt.Diff()
	require.NoError(t, stats.Error)
	assert.True(t, stats.IsEmpty())
}

// TestGitWorktreeDiff_UnopenableGitDir_ReturnsEmptyStatsNoError covers the case where
// a ".git" entry exists (so the cheap os.Stat existence check passes) but doesn't open
// as a usable repository — treated the same as "not a git repository" rather than
// surfaced as an error, matching every "not a git repository" stderr-matching branch
// the old subprocess implementation had.
func TestGitWorktreeDiff_UnopenableGitDir_ReturnsEmptyStatsNoError(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".git"), []byte("not a real gitdir pointer"), 0644))

	wt := NewGitWorktreeFromStorage(dir, dir, "test-unopenable-git", "main", "deadbeef")
	require.NotNil(t, wt)

	stats := wt.Diff()
	require.NoError(t, stats.Error)
	assert.True(t, stats.IsEmpty())
}

// TestGitWorktreeDiff_SanitizesInvalidUTF8_When_DiffContainsNonUTF8Bytes is the regression
// test for the "[internal] marshal message: proto: field session.v1.DiffStats.content
// contains invalid UTF-8" crash: git diff output is raw bytes and can contain sequences
// that are not valid UTF-8 (e.g. a file written in a non-UTF-8 encoding). DiffStats.Content
// is later copied verbatim into a proto3 string field, which panics/errors at marshal time
// on invalid UTF-8, so Diff() must sanitize before storing.
func TestGitWorktreeDiff_SanitizesInvalidUTF8_When_DiffContainsNonUTF8Bytes(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	wt, _, err := NewGitWorktree(repoDir, "test-invalid-utf8-diff")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	defer func() { _ = wt.Cleanup() }()

	// Latin-1 encoded byte 0xE9 ("é") is not valid UTF-8 on its own.
	invalidUTF8 := []byte("some non-utf8 content: \xe9\n")
	require.NoError(t, os.WriteFile(filepath.Join(wt.worktreePath, "latin1.txt"), invalidUTF8, 0644))

	cmd := safeexec.CommandContext(context.Background(), "git", "-C", wt.worktreePath, "add", "latin1.txt")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git add failed: %s", out)

	stats := wt.Diff()
	require.NoError(t, stats.Error)
	assert.True(t, utf8.ValidString(stats.Content), "Diff().Content must always be valid UTF-8")
	assert.NotEmpty(t, stats.Content)
}

// TestGitWorktreeDiffWithContextLines covers the context_lines contract:
// 0 = default (3), positive = literal count, negative = whole file.
func TestGitWorktreeDiffWithContextLines(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)

	wt, _, err := NewGitWorktree(repoDir, "test-diff-context")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	defer func() { _ = wt.Cleanup() }()

	var base strings.Builder
	for i := 1; i <= 41; i++ {
		fmt.Fprintf(&base, "line %d\n", i)
	}
	path := filepath.Join(wt.GetWorktreePath(), "ctx.txt")
	require.NoError(t, os.WriteFile(path, []byte(base.String()), 0644))
	for _, args := range [][]string{{"add", "ctx.txt"}, {"commit", "-m", "base", "--no-gpg-sign"}} {
		cmd := safeexec.CommandContext(context.Background(), "git", args...)
		cmd.Dir = wt.GetWorktreePath()
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, string(out))
	}
	head := safeexec.CommandContext(context.Background(), "git", "rev-parse", "HEAD")
	head.Dir = wt.GetWorktreePath()
	sha, err := head.Output()
	require.NoError(t, err)
	wt.baseCommitSHA = strings.TrimSpace(string(sha))

	// Change only line 21 so every other line is context.
	changed := strings.Replace(base.String(), "line 21\n", "LINE 21\n", 1)
	require.NoError(t, os.WriteFile(path, []byte(changed), 0644))

	contextOf := func(n int) int {
		stats := wt.DiffWithContextLines(n)
		require.NoError(t, stats.Error)
		count := 0
		for _, l := range strings.Split(stats.Content, "\n") {
			if strings.HasPrefix(l, " ") {
				count++
			}
		}
		return count
	}

	assert.Equal(t, 6, contextOf(0), "0 must mean the default of 3 lines on each side")
	assert.Equal(t, wt.Diff().Content, wt.DiffWithContextLines(0).Content, "Diff() must equal the default context diff")
	assert.Equal(t, 20, contextOf(10), "positive values are literal counts per side")
	assert.Equal(t, 40, contextOf(-1), "negative means every unchanged line")
}

// diffHeaders maps each file of a unified diff to its metadata lines.
func diffHeaders(diff string) map[string][]string {
	out := map[string][]string{}
	path := ""
	for _, l := range strings.Split(diff, "\n") {
		if rest, ok := strings.CutPrefix(l, "diff --git a/"); ok {
			path, _, _ = strings.Cut(rest, " b/")
			out[path] = nil
			continue
		}
		for _, prefix := range []string{"index ", "old mode ", "new mode ", "new file mode ", "deleted file mode ", "Binary files "} {
			if strings.HasPrefix(l, prefix) {
				out[path] = append(out[path], l)
			}
		}
	}
	return out
}

// The "Viewed" marks in the web UI identify a file's content by the blob ids on the
// "index" line, so Diff() must print the ids and modes git itself would.
func TestGitWorktreeDiff_should_PrintGitsOwnHeaderLines_When_WorkingTreeDiffers(t *testing.T) {
	t.Parallel()
	repoDir := setupTestRepo(t)
	wt, _, err := NewGitWorktree(repoDir, "test-diff-blob-ids")
	require.NoError(t, err)
	require.NoError(t, wt.Setup())
	defer func() { _ = wt.Cleanup() }()
	dir := wt.GetWorktreePath()

	write := func(name, content string, mode os.FileMode) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), mode))
		require.NoError(t, os.Chmod(filepath.Join(dir, name), mode))
	}
	write("funcs.go", "func a() {\n}\n\nfunc b() {\n}\n", 0o644)
	write("blob.bin", "\x00one", 0o644)
	write("mode.sh", "echo\n", 0o644)
	write("both.sh", "echo\n", 0o644)
	write("gone.txt", "bye\n", 0o644)
	require.NoError(t, os.Symlink("funcs.go", filepath.Join(dir, "link")))
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-m", "base", "--no-gpg-sign")
	wt.baseCommitSHA = strings.TrimSpace(runGit(t, dir, "rev-parse", "HEAD"))

	write("funcs.go", "func a() {\n\tx()\n}\n\nfunc b() {\n}\n", 0o644)
	write("blob.bin", "\x00two", 0o644)
	write("fresh.bin", "\x00new", 0o644)
	write("fresh.sh", "echo new\n", 0o755)
	write("mode.sh", "echo\n", 0o755)
	write("both.sh", "echo changed\n", 0o755)
	require.NoError(t, os.Remove(filepath.Join(dir, "gone.txt")))
	require.NoError(t, os.Remove(filepath.Join(dir, "link")))
	require.NoError(t, os.Symlink("blob.bin", filepath.Join(dir, "link")))

	stats := wt.Diff()
	require.NoError(t, stats.Error)
	t.Log("\n" + stats.Content)
	runGit(t, dir, "add", "-A") // the oracle: git's own view of the same tree
	want := runGit(t, dir, "diff", "--cached", "--no-renames", "--full-index", "--no-color", wt.baseCommitSHA)
	assert.Equal(t, diffHeaders(want), diffHeaders(stats.Content))

	// The same added text in another function is a different file.
	write("funcs.go", "func a() {\n}\n\nfunc b() {\n\tx()\n}\n", 0o644)
	moved := wt.Diff()
	require.NoError(t, moved.Error)
	assert.NotEqual(t, diffHeaders(stats.Content)["funcs.go"], diffHeaders(moved.Content)["funcs.go"])
	// So is a regenerated untracked binary.
	write("fresh.bin", "\x00newer", 0o644)
	regenerated := wt.Diff()
	require.NoError(t, regenerated.Error)
	assert.NotEqual(t, diffHeaders(moved.Content)["fresh.bin"], diffHeaders(regenerated.Content)["fresh.bin"])
	t.Log("\n" + regenerated.Content) // source of the server-shaped fixtures in the web viewer tests
}
