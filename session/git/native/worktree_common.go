package native

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5"
)

// openWorktreeRepo is the funnel every native worktree/merge call site must use to open
// a worktree or repo path (plan.md's Domain Glossary: "openWorktreeRepo"). It delegates
// to OpenRepo (util.go) rather than duplicating a second
// git.PlainOpenWithOptions(EnableDotGitCommonDir: true) call: tools/lint/norawgitopen
// forbids a second raw call site in this package specifically to prevent the
// EnableDotGitCommonDir omission bug (see getHeadCommitSHA's doc comment) from
// resurfacing at a new call site, so a distinct raw implementation here would either
// trip that lint or need its own nolint carve-out for no benefit over reusing OpenRepo.
func openWorktreeRepo(path string) (*git.Repository, error) {
	return OpenRepo(path)
}

// ResolveCommonDir returns the common git dir of the repository or linked worktree at repoPath:
// "<repoPath>/.git" when that is a directory; otherwise the directory the worktree's `.git`
// redirect file names, followed through that admin dir's `commondir` file to the main
// repository's git dir, as `git rev-parse --git-common-dir` does. Worktree admin dirs live
// under "<common dir>/worktrees", so a repoPath that is itself a linked worktree must not be
// assumed to have a `.git` directory. A path with no `.git` at all keeps the historical
// "<repoPath>/.git" answer so callers fail the way they always did.
func ResolveCommonDir(repoPath string) (string, error) {
	gitPath := filepath.Join(repoPath, ".git")
	info, err := os.Stat(gitPath)
	if err != nil {
		if os.IsNotExist(err) {
			return gitPath, nil
		}
		return "", fmt.Errorf("resolveCommonDir: failed to stat %q: %w", gitPath, err)
	}
	if info.IsDir() {
		return gitPath, nil
	}
	content, err := os.ReadFile(gitPath)
	if err != nil {
		return "", fmt.Errorf("resolveCommonDir: failed to read %q: %w", gitPath, err)
	}
	line := strings.TrimRight(string(content), "\r\n")
	if !strings.HasPrefix(line, gitdirFileLinePrefix) {
		return "", fmt.Errorf("resolveCommonDir: %q does not contain a %q line, got %q", gitPath, gitdirFileLinePrefix, line)
	}
	gitDir := resolveRelativeTo(repoPath, strings.TrimSpace(strings.TrimPrefix(line, gitdirFileLinePrefix)))
	commonRaw, err := os.ReadFile(filepath.Join(gitDir, "commondir"))
	switch {
	case err == nil:
		return resolveRelativeTo(gitDir, strings.TrimSpace(string(commonRaw))), nil
	case os.IsNotExist(err):
		return gitDir, nil
	default:
		return "", fmt.Errorf("resolveCommonDir: failed to read commondir in %q: %w", gitDir, err)
	}
}

// resolveRelativeTo returns p as an absolute, cleaned path, resolving a relative p against base.
func resolveRelativeTo(base, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(base, p))
}

// gitdirFileLinePrefix is the on-disk prefix of a linked worktree's top-level `.git`
// redirect file (WorktreeRedirectFile in plan.md's Domain Glossary): "gitdir: <path>".
const gitdirFileLinePrefix = "gitdir: "

// ResolveWorktreeIndexPath returns the on-disk path of the `index` file that applies to
// the worktree (or main working copy) at path: "<path>/.git/index" when path's `.git`
// is a real directory, or "<gitdir>/index" — the linked worktree's own
// WorktreeAdminDir, read from the `.git` redirect file's "gitdir: <path>" line —
// when it's a file. Needed because MergeMainIntoWorktree's native path may run against
// either kind of worktree (plan.md's Domain Glossary).
func ResolveWorktreeIndexPath(path string) (string, error) {
	gitPath := filepath.Join(path, ".git")
	info, err := os.Stat(gitPath)
	if err != nil {
		return "", fmt.Errorf("resolveWorktreeIndexPath: failed to stat %q: %w", gitPath, err)
	}
	if info.IsDir() {
		return filepath.Join(gitPath, "index"), nil
	}
	return resolveIndexPathFromRedirectFile(gitPath)
}

// resolveIndexPathFromRedirectFile reads a linked worktree's `.git` redirect file
// (gitdirFilePath) and returns the index path inside the WorktreeAdminDir it points to.
func resolveIndexPathFromRedirectFile(gitdirFilePath string) (string, error) {
	content, err := os.ReadFile(gitdirFilePath)
	if err != nil {
		return "", fmt.Errorf("resolveWorktreeIndexPath: failed to read %q: %w", gitdirFilePath, err)
	}
	line := strings.TrimRight(string(content), "\r\n")
	if !strings.HasPrefix(line, gitdirFileLinePrefix) {
		return "", fmt.Errorf("resolveWorktreeIndexPath: %q does not contain a %q line, got %q", gitdirFilePath, gitdirFileLinePrefix, line)
	}
	adminDir := strings.TrimSpace(strings.TrimPrefix(line, gitdirFileLinePrefix))
	if adminDir == "" {
		return "", fmt.Errorf("resolveWorktreeIndexPath: %q has an empty gitdir target", gitdirFilePath)
	}
	return filepath.Join(adminDir, "index"), nil
}
