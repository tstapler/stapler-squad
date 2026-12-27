package git

import (
	"fmt"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/tstapler/stapler-squad/config"
	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/git/native"
	"github.com/tstapler/stapler-squad/session/tmux"

	"github.com/go-git/go-git/v5/plumbing"
	"golang.org/x/sync/singleflight"
)

// getWorktreeDirectory returns the base directory fresh worktree paths are computed
// under. It must return a symlink-resolved path: git itself resolves symlinks when it
// records a worktree's path in .git/worktrees/<id>/gitdir, so
// nativeFindExistingWorktreeForBranch (which reads that path back) sees the resolved form.
// If this
// function returned an unresolved path (e.g. macOS's /tmp -> /private/tmp, or any
// symlinked/NFS-automounted config dir), a freshly-computed path and the same worktree's
// git-reported path would differ as strings despite naming the identical directory --
// exactly the mismatch that broke worktree-reuse identity checks (see
// TestBacklogFullLifecycle_SDDTriageWorktreeIsReusedBySpawnedWorkSession).
func getWorktreeDirectory() (string, error) {
	configDir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}

	dir := filepath.Join(configDir, "worktrees")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("failed to create worktree base directory %s: %w", dir, err)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", fmt.Errorf("failed to resolve worktree base directory %s: %w", dir, err)
	}
	return resolved, nil
}

var lastWorktreeStamp atomic.Int64

// uniqueWorktreeSuffix returns now in hex, bumped past the last value handed out. The clock
// can repeat, and two repos sharing one worktree path check out into each other.
func uniqueWorktreeSuffix(now time.Time) string {
	for {
		last := lastWorktreeStamp.Load()
		next := max(now.UnixNano(), last+1)
		if lastWorktreeStamp.CompareAndSwap(last, next) {
			return fmt.Sprintf("%x", next)
		}
	}
}

// IsDirtyCacheTTL is the duration for which a dirty (has changes) result is considered fresh.
// 30s keeps the review queue responsive when uncommitted changes are present.
// InvalidateDirtyCache() is called after commits/pushes so critical paths remain snappy.
const IsDirtyCacheTTL = 30 * time.Second

// IsDirtyCleanCacheTTL is the TTL when the worktree is known to be clean (see
// native.CleanCacheTTL for the rationale).
const IsDirtyCleanCacheTTL = native.CleanCacheTTL

// IsDirtyErrorCacheTTL is the TTL applied when `git status` itself fails (e.g. the
// worktree directory is missing — a stale path left behind by a rework/reopen cycle).
// Without a backoff, a broken worktree gets re-checked on every poller tick (every few
// seconds), burning a subprocess spawn per tick indefinitely; 60s keeps failure visible
// in logs at a sane rate while still recovering quickly once the worktree is fixed.
const IsDirtyErrorCacheTTL = 60 * time.Second

// IsDirtyErrorCacheMaxTTL caps the exponential backoff applied to consecutive status
// failures (60s, 2m, 4m, ... up to 30m).
const IsDirtyErrorCacheMaxTTL = 30 * time.Minute

// dirtyCacheState is the immutable snapshot stored in GitWorktree.isDirtyCache.
// atomic.Value replaces the previous sync.RWMutex + two fields; readers do a
// lock-free Load() on the hot per-tick path.
type dirtyCacheState struct {
	dirty bool
	time  time.Time
	err   error
	// failures counts consecutive status failures; drives the exponential error TTL.
	failures int
}

// GitWorktree manages git worktree operations for a session
type GitWorktree struct {
	// Path to the repository
	repoPath string
	// Path to the worktree
	worktreePath string
	// Name of the session
	sessionName string
	// Branch name for the worktree
	branchName string
	// Base commit hash for the worktree
	baseCommitSHA string
	// runner is the CommandRunner execution seam (session/tmux, reused here
	// per ADR-002) every git/gh subprocess invocation in this package routes
	// through unconditionally. Defaults to tmux.LocalRunner{} via
	// commandRunner() below when unset, so every existing construction path
	// keeps working unchanged. Phase 2 (SSH remote workspaces) swaps this at
	// construction time for a remote-backed implementation; tests swap it
	// via WithCommandRunner for a spy. This package previously also carried
	// a cmdExec executor.Executor field (a plain, never circuit-breaker-
	// wrapped test-injection seam predating this one) — removed once
	// runGitCommand's last cmdExec-gated branch was migrated onto runner,
	// since nothing else in the package ever read it. See ADR-002's
	// addendum.
	runner tmux.CommandRunner
	// refBackend overrides the process-wide backend for git operations; nil means gitprovider.Backend().
	refBackend backend.Backend

	// ghRepo, when set, is the --repo value for `gh pr` and `gh run` calls.
	ghRepo string

	// retrySleep overrides the backoff sleep in the Ground-Truth Re-Query loops;
	// nil means time.Sleep. Tests inject it to run the race winner at a loop
	// boundary instead of on a wall-clock timer.
	retrySleep func(time.Duration)

	// dirtyChecker computes IsDirtyWithHint's uncached "is the worktree dirty"
	// result. Defaults to worktreeIsDirty (go-git's Worktree.Status(), no
	// subprocess — see worktree_git.go) via dirtyCheckerFunc() below; tests in
	// this package override the field directly (same-package access) to
	// simulate a racing cache writer or a persistent failure without needing a
	// real git worktree on disk for every case.
	dirtyChecker func(worktreePath string) (bool, error)

	// settingsAsideRoot overrides where uncommittable settings are saved; empty means
	// under the config directory.
	settingsAsideRoot string

	// worktreePruner drops git worktree admin entries whose directories are gone.
	// Defaults to nativeWorktreePrune; tests override it to observe calls.
	worktreePruner func(repoPath string) error

	// ponytail: atomic.Value replaces sync.RWMutex+bool+time — lock-free reads on the fast cache-hit path
	isDirtyCache atomic.Value // stores dirtyCacheState; zero value = cache invalid

	// isDirtySF coalesces concurrent dirty-checks on the same worktree so only
	// one in-process status check runs at a time.
	isDirtySF singleflight.Group //nolint:exhaustruct

	// lastLoggedStatusErr is the last status-failure message ShouldLogStatusError
	// reported, so a persistent failure is logged once per state change.
	lastLoggedStatusErr atomic.Pointer[string]

	// gitignoreFS caches the filesystem reads go-git's Worktree.Status() issues
	// while re-walking gitignore patterns on every call — see worktreeIsDirty and
	// HasStagedChanges. Zero value is ready to use; cleared by InvalidateDirtyCache.
	gitignoreFS gitignoreFSCache

	// headTreeCache memoizes the HEAD tree hash walk worktreeIsDirtyFast and
	// HasStagedChanges both need — see headTreeHashCache's doc comment. Zero
	// value is ready to use; cleared by InvalidateDirtyCache (defensive —
	// keying by HEAD's own hash already self-invalidates on every HEAD move).
	headTreeCache headTreeHashCache
}

// GitWorktreeOption is a functional option for GitWorktree construction,
// mirroring session/tmux's TmuxSessionOption. Trailing/variadic on every
// constructor that builds a *GitWorktree, so existing call sites are
// unaffected.
type GitWorktreeOption func(*GitWorktree)

// WithCommandRunner injects a CommandRunner, overriding the
// tmux.LocalRunner{} default every constructor otherwise applies. Used to
// swap in a remote-backed CommandRunner (Phase 2 of ssh-remote-workspaces)
// or a test spy that records/controls what the worktree's git/gh subprocess
// calls do.
func WithCommandRunner(r tmux.CommandRunner) GitWorktreeOption {
	return func(g *GitWorktree) {
		g.runner = r
	}
}

// NewGitWorktreeFromCommitSHA creates a new GitWorktree that will branch from the given
// commitSHA when Setup() is called, instead of branching from the current HEAD.
// This is used by ForkFromCheckpoint to recreate the exact git state at checkpoint time.
func NewGitWorktreeFromCommitSHA(repoPath, sessionName, branchName, commitSHA string, opts ...GitWorktreeOption) (*GitWorktree, string, error) {
	if commitSHA == "" {
		return nil, "", fmt.Errorf("commitSHA must not be empty")
	}
	if repoPath == "" {
		// filepath.Abs("") below would otherwise silently resolve to the
		// process's own cwd instead of erroring — reject up front so a caller
		// that failed to resolve a real path fails loudly here.
		return nil, "", fmt.Errorf("repoPath must not be empty")
	}

	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		log.Error("git worktree path abs error, falling back to repoPath", "path", repoPath, "err", err)
		absPath = repoPath
	}

	resolvedRepoPath, err := findGitRepoRoot(absPath)
	if err != nil {
		return nil, "", err
	}

	worktreeDir, err := getWorktreeDirectory()
	if err != nil {
		return nil, "", err
	}

	sanitizedName := sanitizeBranchName(sessionName)
	worktreePath, err := joinWithinDir(worktreeDir, sanitizedName)
	if err != nil {
		return nil, "", err
	}
	worktreePath = worktreePath + "_" + uniqueWorktreeSuffix(time.Now())

	g := &GitWorktree{
		repoPath:      resolvedRepoPath,
		sessionName:   sessionName,
		branchName:    branchName,
		worktreePath:  worktreePath,
		baseCommitSHA: commitSHA,
		runner:        tmux.LocalRunner{},
	}
	for _, opt := range opts {
		opt(g)
	}
	return g, branchName, nil
}

func NewGitWorktreeFromStorage(repoPath string, worktreePath string, sessionName string, branchName string, baseCommitSHA string, opts ...GitWorktreeOption) *GitWorktree {
	return NewGitWorktreeFromStorageWithExecutor(repoPath, worktreePath, sessionName, branchName, baseCommitSHA, opts...)
}

// NewGitWorktreeFromStorageWithExecutor creates a GitWorktree from stored data.
// The "WithExecutor" name predates CommandRunner (ADR-002): this used to also accept
// an optional executor.Executor parameter, removed once runGitCommand's last
// executor.Executor-gated branch was migrated onto CommandRunner and nothing else
// in the package read it (see ADR-002's addendum) — use WithCommandRunner instead
// to override how this worktree's subprocesses run.
func NewGitWorktreeFromStorageWithExecutor(repoPath string, worktreePath string, sessionName string, branchName string, baseCommitSHA string, opts ...GitWorktreeOption) *GitWorktree {
	// Return nil if the worktree has no actual paths (empty/invalid worktree)
	if repoPath == "" && worktreePath == "" && branchName == "" {
		return nil
	}

	// Rehydrated worktreePath values may predate this normalization (persisted
	// before CanonicalizeWorktreePath existed) or may already be canonical — either
	// way, normalize on read so in-memory comparisons stay consistent without a data
	// migration. Best-effort and non-fatal: if the directory no longer exists on
	// disk (deleted worktree, stale storage entry), skip normalization rather than
	// let EvalSymlinks's ENOENT propagate — CanonicalizeWorktreePath itself already
	// falls back to filepath.Clean on error, but we gate on os.Stat first so we
	// don't even attempt symlink resolution against a path known to be gone.
	if worktreePath != "" {
		if _, statErr := os.Stat(worktreePath); statErr == nil {
			worktreePath = CanonicalizeWorktreePath(worktreePath)
		}
	}

	g := &GitWorktree{
		repoPath:      repoPath,
		worktreePath:  worktreePath,
		sessionName:   sessionName,
		branchName:    branchName,
		baseCommitSHA: baseCommitSHA,
		runner:        tmux.LocalRunner{},
	}
	for _, opt := range opts {
		opt(g)
	}
	return g
}

// NewGitWorktree creates a new GitWorktree instance
func NewGitWorktree(repoPath string, sessionName string, opts ...GitWorktreeOption) (tree *GitWorktree, branchname string, err error) {
	return NewGitWorktreeWithBranchAndExecutor(repoPath, sessionName, "", opts...)
}

// NewGitWorktreeWithBranch creates a new GitWorktree instance with an optional custom branch name
func NewGitWorktreeWithBranch(repoPath string, sessionName string, customBranch string, opts ...GitWorktreeOption) (tree *GitWorktree, branchname string, err error) {
	return NewGitWorktreeWithBranchAndExecutor(repoPath, sessionName, customBranch, opts...)
}

// ResolveBranchName returns customBranch if set, else a branch name generated
// from sessionName (config.BranchPrefix + sanitizeBranchName(sessionName)) —
// the naming NewGitWorktreeWithBranch has always applied, extracted so
// NewGitWorktreeFromCommitSHA callers that also need branch-name generation
// (e.g. setupFirstTimeWorktree's SessionTypeNewWorktree case) don't duplicate it.
func ResolveBranchName(customBranch, sessionName string) string {
	if customBranch != "" {
		return customBranch
	}
	cfg := config.LoadConfig()
	return fmt.Sprintf("%s%s", cfg.BranchPrefix, sanitizeBranchName(sessionName))
}

// NewGitWorktreeWithBranchAndExecutor creates a new GitWorktree with an optional branch name.
// The "WithExecutor" name predates CommandRunner (ADR-002) — see
// NewGitWorktreeFromStorageWithExecutor's doc comment; use WithCommandRunner to
// override how this worktree's subprocesses run.
func NewGitWorktreeWithBranchAndExecutor(repoPath string, sessionName string, customBranch string, opts ...GitWorktreeOption) (tree *GitWorktree, branchname string, err error) {
	if repoPath == "" {
		// See NewGitWorktreeFromCommitSHA's identical check.
		return nil, "", fmt.Errorf("repoPath must not be empty")
	}

	branchName := ResolveBranchName(customBranch, sessionName)

	// Convert repoPath to absolute path
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		log.Error("git worktree path abs error, falling back to repoPath", "path", repoPath, "err", err)
		// If we can't get absolute path, use original path as fallback
		absPath = repoPath
	}

	repoPath, err = findGitRepoRoot(absPath)
	if err != nil {
		return nil, "", err
	}

	worktreeDir, err := getWorktreeDirectory()
	if err != nil {
		return nil, "", err
	}

	// First check if the branch is already checked out in an existing worktree, via the
	// native go-git implementation (Epic 2.3, Task 2.3.2b).
	existingWorktreePath, found := nativeFindExistingWorktreeForBranch(repoPath, branchName)
	if found {
		// git realpath's the path it reports in 'worktree list' output, so
		// canonicalize before storing to keep this consistent with the
		// already-resolved paths getWorktreeDirectory hands to fresh creates.
		existingWorktreePath = CanonicalizeWorktreePath(existingWorktreePath)
		log.Info("found existing worktree for branch, reusing it", "branch", branchName, "path", existingWorktreePath)
		g := &GitWorktree{
			repoPath:     repoPath,
			sessionName:  sessionName,
			branchName:   branchName,
			worktreePath: existingWorktreePath,
			runner:       tmux.LocalRunner{},
		}
		for _, opt := range opts {
			opt(g)
		}
		return g, branchName, nil
	}

	// No existing worktree found, create a new one with timestamp suffix
	sanitizedName := sanitizeBranchName(sessionName)
	worktreePath, err := joinWithinDir(worktreeDir, sanitizedName)
	if err != nil {
		return nil, "", err
	}
	worktreePath = worktreePath + "_" + uniqueWorktreeSuffix(time.Now())

	g := &GitWorktree{
		repoPath:     repoPath,
		sessionName:  sessionName,
		branchName:   branchName,
		worktreePath: worktreePath,
		runner:       tmux.LocalRunner{},
	}
	for _, opt := range opts {
		opt(g)
	}
	return g, branchName, nil
}

// PreviewWorktreePath returns the directory PREFIX a new worktree would be created
// under - the same filepath.Join(worktreeDir, sanitizeBranchName(sessionName)) that
// NewGitWorktreeWithBranchAndExecutor computes, WITHOUT the "_<random-suffix>" it
// appends at actual creation time (that suffix can't be predicted ahead of the call).
// Performs no git subprocess calls (deliberately skips the existing-worktree-for-branch
// lookup, which shells out to "git worktree list") and, unlike findGitRepoRoot, never
// mutates the filesystem: it only walks up from repoPath looking for an existing git
// repo. A preview is called on every Omnibar keystroke, so it must be a pure read - it
// must not create directories, run `git init`, or create commits the way
// findGitRepoRoot's create-if-missing fallback does for the real creation path.
func PreviewWorktreePath(repoPath, sessionName string) (string, error) {
	absPath, err := filepath.Abs(repoPath)
	if err != nil {
		absPath = repoPath
	}

	if _, err := findExistingGitRepoRootReadOnly(absPath); err != nil {
		return "", err
	}

	worktreeDir, err := getWorktreeDirectory()
	if err != nil {
		return "", err
	}

	sanitizedName := sanitizeBranchName(sessionName)
	return joinWithinDir(worktreeDir, sanitizedName)
}

// findExistingGitRepoRootReadOnly walks up from path looking for an existing git
// repository, without creating or modifying anything on disk. Unlike findGitRepoRoot,
// it errors on a missing directory and does not require the repo to have any commits.
func findExistingGitRepoRootReadOnly(path string) (string, error) {
	if _, err := os.Stat(path); err != nil {
		return "", fmt.Errorf("path does not exist: %s", path)
	}

	currentPath := path
	for {
		if _, err := OpenRepo(currentPath); err == nil {
			return currentPath, nil
		}

		parent := filepath.Dir(currentPath)
		if parent == currentPath {
			return "", fmt.Errorf("failed to find Git repository root from path: %s", path)
		}
		currentPath = parent
	}
}

// GetWorktreePath returns the path to the worktree
func (g *GitWorktree) GetWorktreePath() string {
	return g.worktreePath
}

// commandRunner returns g.runner, defaulting to tmux.LocalRunner{} when
// unset. All constructors set runner explicitly, but this lazy default also
// covers any GitWorktree built without going through them.
func (g *GitWorktree) commandRunner() tmux.CommandRunner {
	if g.runner == nil {
		return tmux.LocalRunner{}
	}
	return g.runner
}

// sleepBeforeRetry waits worktreeAddRetryDelay via g.retrySleep, defaulting to time.Sleep.
func (g *GitWorktree) sleepBeforeRetry() {
	if g.retrySleep != nil {
		g.retrySleep(worktreeAddRetryDelay)
		return
	}
	time.Sleep(worktreeAddRetryDelay)
}

// dirtyCheckerFunc returns g.dirtyChecker, defaulting to hasCommittableChanges.
func (g *GitWorktree) dirtyCheckerFunc() func(string) (bool, error) {
	if g.dirtyChecker == nil {
		return g.hasCommittableChanges
	}
	return g.dirtyChecker
}

// GetBranchName returns the name of the branch associated with this worktree
func (g *GitWorktree) GetBranchName() string {
	return g.branchName
}

// GetRepoPath returns the path to the repository
func (g *GitWorktree) GetRepoPath() string {
	return g.repoPath
}

// GetRepoName returns the name of the repository (last part of the repoPath).
func (g *GitWorktree) GetRepoName() string {
	return filepath.Base(g.repoPath)
}

// GetBaseCommitSHA returns the base commit SHA for the worktree
func (g *GitWorktree) GetBaseCommitSHA() string {
	return g.baseCommitSHA
}

// NewGitWorktreeFromExisting creates a GitWorktree from an existing worktree path
// This is used when connecting to worktrees that were created manually or by deleted sessions
func NewGitWorktreeFromExisting(existingWorktreePath string, sessionName string, opts ...GitWorktreeOption) (*GitWorktree, error) {
	return NewGitWorktreeFromExistingWithExecutor(existingWorktreePath, sessionName, opts...)
}

// NewGitWorktreeFromExistingWithExecutor creates a GitWorktree from an existing worktree path.
// The "WithExecutor" name predates CommandRunner (ADR-002) — see
// NewGitWorktreeFromStorageWithExecutor's doc comment; use WithCommandRunner to
// override how this worktree's subprocesses run.
func NewGitWorktreeFromExistingWithExecutor(existingWorktreePath string, sessionName string, opts ...GitWorktreeOption) (*GitWorktree, error) {
	// Ensure the path exists and is a valid git worktree
	if !IsGitRepo(existingWorktreePath) {
		return nil, fmt.Errorf("path '%s' is not a valid git repository or worktree", existingWorktreePath)
	}

	// Callers may hand in a raw, not-yet-canonicalized path (e.g. rehydrated from
	// storage written before this normalization existed); canonicalize it here so
	// worktreePath comparisons stay consistent with the resolved paths produced by
	// fresh-create and git-list-based reuse paths elsewhere in this package.
	existingWorktreePath = CanonicalizeWorktreePath(existingWorktreePath)

	// Find the repository root from the worktree path
	repoPath, err := findMainRepoPathForWorktree(existingWorktreePath)
	if err != nil {
		return nil, fmt.Errorf("failed to find repository root for worktree '%s': %w", existingWorktreePath, err)
	}

	// Detect the current branch name in the worktree
	branchName, err := getCurrentBranchName(existingWorktreePath)
	if err != nil {
		return nil, fmt.Errorf("failed to detect branch name for worktree '%s': %w", existingWorktreePath, err)
	}

	// Get the base commit SHA (HEAD commit)
	baseCommitSHA, err := getHeadCommitSHA(existingWorktreePath)
	if err != nil {
		// This is not critical - we can continue without it
		log.Warn("failed to get base commit SHA for worktree", "path", existingWorktreePath, "err", err)
		baseCommitSHA = ""
	}

	g := &GitWorktree{
		repoPath:      repoPath,
		worktreePath:  existingWorktreePath,
		sessionName:   sessionName,
		branchName:    branchName,
		baseCommitSHA: baseCommitSHA,
		runner:        tmux.LocalRunner{},
	}
	for _, opt := range opts {
		opt(g)
	}
	return g, nil
}

// nativeFindExistingWorktreeForBranch checks if the given branch is already checked out
// in an existing worktree, sourced from nativeListWorktrees (Epic 2.3, Task 2.3.2b).
// Returns the path to the existing worktree and true if found, empty string and false
// otherwise.
func nativeFindExistingWorktreeForBranch(repoPath, targetBranch string) (string, bool) {
	entries, err := nativeListWorktrees(repoPath)
	if err != nil {
		log.Info("failed to list worktrees for branch check", "err", err)
		return "", false
	}
	targetRef := plumbing.NewBranchReferenceName(targetBranch).String()
	for _, entry := range entries {
		if entry.BranchRef == targetRef {
			return entry.WorktreePath, true
		}
	}
	return "", false
}
