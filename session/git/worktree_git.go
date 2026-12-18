package git

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/object"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/telemetry"
)

// prNumberFromURLRe extracts the trailing PR number from a GitHub PR URL,
// e.g. "https://github.com/owner/repo/pull/148" -> 148. Same pattern as
// backlogdto.ParsePRNumberFromURL, duplicated to keep session/git free of backlog imports.
var prNumberFromURLRe = regexp.MustCompile(`/pull/(\d+)/?$`)

// ghCommandCallsTotal / ghCommandDurationMs mirror github/gh_exec.go's
// runGHCLICommand instrumentation (same metric names, same attribute keys),
// registered separately here because session/git cannot import package
// github to reuse its instruments directly: github/clone.go already imports
// session/git, so the reverse import would be a compile-time cycle — the
// same constraint already documented on isTraversalPathSegment above.
// Registering the same instrument name from two packages against the one
// global meter is expected and merges into a single series — both
// registrations use the identical description text (see the constants
// below) so the merged series never carries two conflicting descriptions.
//
// Registration failures are logged, not fatal, mirroring
// github/telemetry_transport.go's registerGitHubTelemetry: these vars are
// left nil on failure and every call site below nil-guards before using
// them, so a meter that rejects registration (e.g. a duplicate-instrument
// conflict) degrades to "telemetry silently skipped" rather than crashing
// the whole binary at package-init time.
var (
	registerGHCommandTelemetryOnce sync.Once

	ghCommandCallsTotal metric.Int64Counter
	ghCommandDurationMs metric.Int64Histogram
)

func init() {
	registerGHCommandTelemetry()
}

// githubCallsTotalDescription / githubCallDurationMsDescription must stay
// byte-identical to the descriptions github/telemetry_transport.go's
// registerGitHubTelemetry registers under the same two instrument names
// (github.calls_total / github.call.duration_ms) — two different
// descriptions for the same instrument name is a duplicate-instrument
// conflict most OTel SDKs warn or error on.
const (
	githubCallsTotalDescription     = "Count of GitHub API calls (native HTTP and gh CLI subprocess), tagged by call origin, call site, and resource where applicable"
	githubCallDurationMsDescription = "GitHub API call latency in milliseconds (native HTTP and gh CLI subprocess)"
)

// registerGHCommandTelemetry registers this package's gh-CLI call
// instruments against telemetry.GetMeter(). Safe to call before
// telemetry.Initialize (returns a no-op meter) and idempotent via
// sync.Once, matching github/telemetry_transport.go's
// registerGitHubTelemetry pattern.
func registerGHCommandTelemetry() {
	registerGHCommandTelemetryOnce.Do(func() {
		registerGHCommandTelemetryWithMeter(telemetry.GetMeter())
	})
}

// registerGHCommandTelemetryWithMeter does the actual instrument
// registration against meter. Split out from registerGHCommandTelemetry so
// tests can exercise the non-fatal-on-error path with a meter constructed to
// fail, since a real OTel SDK meter's registration call doesn't itself
// return an error for the specific duplicate-name/description conflict this
// fix targets (that surfaces later, asynchronously, via the SDK's error
// handler) — only for other rejections such as an invalid instrument name.
func registerGHCommandTelemetryWithMeter(meter metric.Meter) {
	var err error
	if ghCommandCallsTotal, err = meter.Int64Counter("github.calls_total",
		metric.WithDescription(githubCallsTotalDescription)); err != nil {
		log.Error("session/git: failed to register github.calls_total", "err", err)
	}

	if ghCommandDurationMs, err = meter.Int64Histogram("github.call.duration_ms",
		metric.WithDescription(githubCallDurationMsDescription),
		metric.WithUnit("ms")); err != nil {
		log.Error("session/git: failed to register github.call.duration_ms", "err", err)
	}
}

// SetGHRepo points `gh pr` and `gh run` calls at repo ("[HOST/]OWNER/REPO")
// instead of the one gh infers from the worktree's remote.
func (g *GitWorktree) SetGHRepo(repo string) { g.ghRepo = repo }

// runGHCommand wraps a `gh` CLI invocation routed through g.commandRunner()
// with span/metric telemetry, matching github/gh_exec.go's runGHCLICommand
// shape for the sites that adapter can't reach (see ghCommandCallsTotal's
// doc comment for why this can't just call runGHCLICommand directly). It
// does not attempt to set a github.call.origin attribute: none of
// GitWorktree's gh-CLI methods thread a caller-supplied context today (each
// builds its own context.WithTimeout(context.Background(), ...) internally,
// unchanged by Epic 1.1's scope), so there is never a tagged origin to read
// here even where the import cycle wasn't in the way.
func (g *GitWorktree) runGHCommand(ctx context.Context, callSite string, args ...string) ([]byte, error) {
	ctx, span := telemetry.StartSpan(ctx, "gh."+callSite, trace.WithSpanKind(trace.SpanKindClient))
	defer span.End()

	attrs := []attribute.KeyValue{
		attribute.String("process.command", "gh"),
		attribute.String("github.call_site", callSite),
	}
	span.SetAttributes(attrs...)

	if g.ghRepo != "" && len(args) > 0 && (args[0] == "pr" || args[0] == "run") {
		args = append(slices.Clip(args), "--repo", g.ghRepo)
	}

	start := time.Now()
	output, err := g.commandRunner().Run(ctx, g.worktreePath, "gh", args...)
	duration := time.Since(start)

	if ghCommandCallsTotal != nil {
		ghCommandCallsTotal.Add(ctx, 1, metric.WithAttributes(attrs...))
	}
	if ghCommandDurationMs != nil {
		ghCommandDurationMs.Record(ctx, duration.Milliseconds(), metric.WithAttributes(attrs...))
	}

	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}

	return output, err
}

// pushSetUpstream is `git push -u origin <branch>` from the worktree.
func (g *GitWorktree) pushSetUpstream(ctx context.Context) error {
	if g.branchName == "" {
		return fmt.Errorf("worktree has no branch name to push")
	}
	return g.gitBackend().Push(ctx, g.locate(g.worktreePath), backend.PushRequest{
		Remote: "origin", Branch: backend.BranchName(g.branchName), SetUpstream: true,
	})
}

// PushChanges commits and pushes changes in the worktree to the remote branch
func (g *GitWorktree) PushChanges(commitMessage string, open bool) error {
	if err := g.checkGHCLI(); err != nil {
		return err
	}

	// Check if there are any changes to commit
	isDirty, err := g.isDirtyForUserAction()
	if err != nil {
		return fmt.Errorf("failed to check for changes: %w", err)
	}

	if isDirty {
		if err := g.stageAndCommit(commitMessage); err != nil {
			return err
		}
		g.InvalidateDirtyCache()
	}

	// First push the branch to remote to ensure it exists
	pushCtx, pushCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer pushCancel()
	if _, err := g.runGHCommand(pushCtx, "repo.sync_source", "repo", "sync", "--source", "-b", g.branchName); err != nil {
		// If sync fails, try creating the branch on remote first
		gitPushCtx, gitPushCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer gitPushCancel()
		if pushErr := g.pushSetUpstream(gitPushCtx); pushErr != nil {
			log.Error("failed to push branch", "err", pushErr)
			return fmt.Errorf("failed to push branch: %w", pushErr)
		}
	}

	// Now sync with remote
	syncCtx, syncCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer syncCancel()
	if output, err := g.runGHCommand(syncCtx, "repo.sync", "repo", "sync", "-b", g.branchName); err != nil {
		log.Error("failed to sync changes", "err", err)
		return fmt.Errorf("failed to sync changes: %s (%w)", output, err)
	}

	// Open the branch in the browser
	if open {
		if err := g.OpenBranchURL(); err != nil {
			// Just log the error but don't fail the push operation
			log.Error("failed to open branch URL", "err", err)
		}
	}

	return nil
}

// CommitChanges commits changes locally without pushing to remote
func (g *GitWorktree) CommitChanges(commitMessage string) error {
	// Check if there are any changes to commit
	isDirty, err := g.isDirtyForUserAction()
	if err != nil {
		return fmt.Errorf("failed to check for changes: %w", err)
	}

	if isDirty {
		if err := g.stageAndCommit(commitMessage); err != nil {
			return err
		}
		g.InvalidateDirtyCache()
	}

	return nil
}

// RenameBranch renames the worktree's current branch in place (git branch -m) and
// updates g.branchName to match. Used to move a worktree created under a
// provisional name onto the final branch name once it's known, without losing the
// worktree's existing content or commits — e.g. TriggerTriage names its worktree
// before the LLM call reveals the item's slug, then renames it afterward to the
// same "backlog/<item>" branch a later SpawnSessionFromItem will look for.
func (g *GitWorktree) RenameBranch(newBranchName string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := g.gitBackend().RenameCurrentBranch(ctx, g.locate(g.worktreePath), backend.BranchName(newBranchName)); err != nil {
		return fmt.Errorf("failed to rename branch to %q: %w", newBranchName, err)
	}
	g.branchName = newBranchName
	return nil
}

// stageAndCommit stages all changes (minus scaffolding), then commits — unless
// the only staged change was a scaffolding file that staging just untracked, in
// which case it skips the commit gracefully instead of failing on git's
// "nothing to commit". Shared by CommitChanges and PushChanges, whose stage/
// commit sequence is otherwise identical.
func (g *GitWorktree) stageAndCommit(commitMessage string) error {
	if err := g.StageAllExceptScaffolding(); err != nil {
		log.Error("failed to stage changes", "err", err)
		return fmt.Errorf("failed to stage changes: %w", err)
	}

	hasStaged, err := g.HasStagedChanges()
	if err != nil {
		log.Error("failed to check staged changes", "err", err)
		return fmt.Errorf("failed to check staged changes: %w", err)
	}
	if !hasStaged {
		return nil
	}

	repo, err := OpenRepo(g.worktreePath)
	if err != nil {
		return fmt.Errorf("failed to open git repo at %s: %w", g.worktreePath, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to get worktree at %s: %w", g.worktreePath, err)
	}
	author, err := resolveCommitAuthorIdentity(repo)
	if err != nil {
		log.Error("failed to resolve commit author identity", "err", err)
		return fmt.Errorf("failed to resolve commit author identity: %w", err)
	}
	// go-git never runs hooks, so there's no equivalent needed for the
	// subprocess call's --no-verify.
	if _, err := worktree.Commit(commitMessage, &git.CommitOptions{Author: author}); err != nil {
		log.Error("failed to commit changes", "err", err)
		return fmt.Errorf("failed to commit changes: %w", err)
	}
	return nil
}

// resolveCommitAuthorIdentity resolves the author identity for a commit made
// via go-git's Worktree.Commit, mirroring real `git commit`'s own resolution
// order: GIT_AUTHOR_NAME/GIT_AUTHOR_EMAIL env vars first (checked
// independently per field, matching git's own ident resolution — one can be
// set without the other), then the repo's config (local `user.name`/
// `user.email` in .git/config, falling back per-field to global
// ~/.gitconfig via ConfigScoped). Deliberately does not hardcode a
// placeholder identity — unlike util.go's createInitialCommit, which is a
// special-case bootstrap commit for a brand-new empty repo, this commit
// represents real session work and must be attributed to whoever actually
// configured this environment.
func resolveCommitAuthorIdentity(repo *git.Repository) (*object.Signature, error) {
	name := os.Getenv("GIT_AUTHOR_NAME")
	email := os.Getenv("GIT_AUTHOR_EMAIL")
	if name != "" && email != "" {
		return &object.Signature{Name: name, Email: email, When: time.Now()}, nil
	}

	cfg, err := repo.ConfigScoped(config.GlobalScope)
	if err != nil {
		return nil, fmt.Errorf("failed to read git config: %w", err)
	}
	if name == "" {
		name = cfg.User.Name
	}
	if email == "" {
		email = cfg.User.Email
	}
	if name == "" || email == "" {
		return nil, fmt.Errorf("no git author identity configured (set GIT_AUTHOR_NAME/GIT_AUTHOR_EMAIL or git config user.name/user.email)")
	}
	return &object.Signature{Name: name, Email: email, When: time.Now()}, nil
}

// StageAllExceptScaffolding stages all worktree changes (`git add .`) and then
// untracks any staged path matching ScaffoldingExcludePatterns, so backlog
// automation scaffolding files (.backlog-context.md, .claude/commands/backlog/*)
// don't get (re)committed even if they were already tracked in this branch's
// history — gitignore/info-exclude rules only stop a NEW path from being
// staged, not one that's already in the index (see UntrackScaffolding's doc
// comment). Deliberately fails open on the untrack step (logs and continues
// rather than blocking a real commit) — the CI backstop workflow
// (.github/workflows/backlog-scaffolding-guard.yml) is the second, independent
// layer for the rare case where the untrack step itself errors.
func (g *GitWorktree) StageAllExceptScaffolding() error {
	repo, err := OpenRepo(g.worktreePath)
	if err != nil {
		return fmt.Errorf("failed to stage changes: %w", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return fmt.Errorf("failed to stage changes: %w", err)
	}
	// AddOptions{All: true} is the `git add -A` equivalent — it stages
	// deletions as well as new/modified files (verified against
	// TestStageAllExceptScaffolding_StagesDeletedFiles).
	if err := worktree.AddWithOptions(&git.AddOptions{All: true}); err != nil {
		return fmt.Errorf("failed to stage changes: %w", err)
	}

	// Fails closed: committing the injected hooks would merge them into the base branch.
	if err := unstageInjectedSettings(g.worktreePath); err != nil {
		return fmt.Errorf("failed to unstage injected settings: %w", err)
	}

	removed, err := UntrackScaffolding(g.worktreePath, ScaffoldingExcludePatterns)
	if err != nil {
		log.Error("failed to untrack scaffolding files before commit", "worktree", g.worktreePath, "err", err)
	} else if len(removed) > 0 {
		log.Info("untracked scaffolding file(s) before commit", "worktree", g.worktreePath, "files", removed)
	}
	return nil
}

// HasStagedChanges reports whether the git index differs from HEAD — i.e.
// whether a commit right now would actually record anything. Used after
// StageAllExceptScaffolding so a commit whose only staged change was a
// just-untracked scaffolding file is skipped gracefully instead of failing on
// "nothing to commit".
//
// Uses worktreeStagedDirty (see worktree_dirty_fast.go) instead of go-git's
// Worktree.Status() — untracked files are never in the index by definition, so
// they're naturally excluded from this comparison exactly like go-git's own
// git.Untracked exclusion was (see TestCommitChanges_SkipsCommitGracefully_WhenOnlyScaffoldingStaged,
// the "brand-new scaffolding file added, then untracked again" case).
func (g *GitWorktree) HasStagedChanges() (bool, error) {
	repo, err := OpenRepo(g.worktreePath)
	if err != nil {
		return false, fmt.Errorf("failed to check staged changes: %w", err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return false, fmt.Errorf("failed to check staged changes: %w", err)
	}
	headHashes, err := cachedHeadTreeHashes(repo, &g.headTreeCache)
	if err != nil {
		return false, fmt.Errorf("failed to check staged changes: %w", err)
	}
	return worktreeStagedDirty(idx, headHashes), nil
}

// PrimeDirtyCacheAt sets the dirty-cache timestamp to t without running git status.
// Use this to stagger per-session cache expiry so sessions added to the poller
// within a short window don't all expire simultaneously and burst-launch git subprocesses.
func (g *GitWorktree) PrimeDirtyCacheAt(t time.Time) {
	g.isDirtyCache.Store(dirtyCacheState{dirty: false, time: t})
}

// InvalidateDirtyCache clears the IsDirty cache so the next call re-runs git status.
// Call this whenever worktree state changes outside of Claude's control (e.g. after a
// manual commit, after running git operations, or in tests after writing files directly).
func (g *GitWorktree) InvalidateDirtyCache() {
	g.isDirtyCache.Store(dirtyCacheState{}) // zero time signals "cache invalid"
	g.gitignoreFS.Reset()
	g.headTreeCache.Reset() // defensive reset — see headTreeCache's doc comment
}

// IsDirty checks if the worktree has uncommitted changes.
// Results are cached for IsDirtyCacheTTL (dirty) or IsDirtyCleanCacheTTL (clean).
func (g *GitWorktree) IsDirty() (bool, error) {
	return g.IsDirtyWithHint(false)
}

// isDirtyCacheTTL returns the TTL to apply based on the current cached state.
// Clean worktrees use a longer TTL because they won't change while the session is idle,
// and InvalidateDirtyCache() fires on every code path that could make them dirty. A
// cached error (e.g. worktree directory missing) gets its own short backoff so a broken
// worktree isn't re-checked on every poller tick.
func isDirtyCacheTTL(state dirtyCacheState) time.Duration {
	switch {
	case state.err != nil:
		return dirtyErrorBackoff(state.failures)
	case state.dirty:
		return IsDirtyCacheTTL
	default:
		return IsDirtyCleanCacheTTL
	}
}

// isDirtyForUserAction is IsDirty, except a cached failure is dropped first so an
// explicit commit/push retries immediately instead of waiting out the backoff.
func (g *GitWorktree) isDirtyForUserAction() (bool, error) {
	if g.GitStatusUnavailable() {
		g.InvalidateDirtyCache()
	}
	return g.IsDirty()
}

// dirtyErrorBackoff returns IsDirtyErrorCacheTTL doubled per consecutive failure
// beyond the first, capped at IsDirtyErrorCacheMaxTTL.
func dirtyErrorBackoff(failures int) time.Duration {
	ttl := IsDirtyErrorCacheTTL
	for i := 1; i < failures && ttl < IsDirtyErrorCacheMaxTTL; i++ {
		ttl *= 2
	}
	return min(ttl, IsDirtyErrorCacheMaxTTL)
}

// GitStatusUnavailable reports whether the last git-status check failed (e.g. the
// worktree's gitdir no longer exists), so callers can show a degraded state.
func (g *GitWorktree) GitStatusUnavailable() bool {
	v := g.isDirtyCache.Load()
	if v == nil {
		return false
	}
	return v.(dirtyCacheState).err != nil
}

// ShouldLogStatusError reports whether err differs from the last status failure
// already reported, so a persistent failure is logged once instead of every poll.
// A successful check clears the memory, so a later failure is logged again.
func (g *GitWorktree) ShouldLogStatusError(err error) bool {
	msg := err.Error()
	if prev := g.lastLoggedStatusErr.Load(); prev != nil && *prev == msg {
		return false
	}
	g.lastLoggedStatusErr.Store(&msg)
	return true
}

// LogStatusErrorOnce warns about a status failure once per distinct error (see
// ShouldLogStatusError); repeated polls of the same failure stay silent.
func (g *GitWorktree) LogStatusErrorOnce(session string, err error) {
	if g.ShouldLogStatusError(err) {
		log.Warn("git status unavailable; backing off", "session", session, "err", err)
	}
}

// IsDirtyWithHint checks if the worktree has uncommitted changes.
// When claudeActive is true the subprocess is skipped entirely and the cached value is returned
// (or false if no cached value is available yet), because Claude never modifies worktree state
// while it is actively generating output.
func (g *GitWorktree) IsDirtyWithHint(claudeActive bool) (bool, error) {
	// Fast path: lock-free atomic load; TTL varies by cached state (dirty/clean/error).
	// dirty → IsDirtyCacheTTL (30s); clean → IsDirtyCleanCacheTTL (5min); error → exponential backoff from IsDirtyErrorCacheTTL (60s) up to IsDirtyErrorCacheMaxTTL.
	if v := g.isDirtyCache.Load(); v != nil {
		state := v.(dirtyCacheState)
		if claudeActive || (!state.time.IsZero() && time.Since(state.time) < isDirtyCacheTTL(state)) {
			if state.err != nil {
				return false, state.err
			}
			return state.dirty, nil
		}
	} else if claudeActive {
		return false, nil
	}

	// Slow path: check via go-git's Worktree.Status() (no subprocess — the
	// `prefer-go-git-over-subshells` skill), wrapped in singleflight so
	// concurrent callers coalesce onto a single status check rather than each
	// paying their own status-computation cost.
	type dirtyResult struct {
		dirty bool
		err   error
	}
	// The cache write lives inside the singleflight so callers sharing one result
	// count a single failure (not one per caller) toward the backoff.
	v, _, _ := g.isDirtySF.Do(g.worktreePath, func() (interface{}, error) {
		dirty, subErr := g.dirtyCheckerFunc()(g.worktreePath)
		prev, _ := g.isDirtyCache.Load().(dirtyCacheState)
		if subErr != nil {
			// A stale/missing path (e.g. a gitdir that was under /tmp) will not come
			// back on its own, so back off instead of re-checking every poller tick.
			wrapped := fmt.Errorf("failed to check worktree status: %w", subErr)
			failures := 1
			if prev.err != nil {
				failures = prev.failures + 1
			}
			g.isDirtyCache.Store(dirtyCacheState{time: time.Now(), err: wrapped, failures: failures})
			return dirtyResult{dirty, wrapped}, nil
		}
		if prev.err != nil || g.lastLoggedStatusErr.Load() != nil {
			log.Info("git status available again", "worktree", g.worktreePath)
		}
		g.lastLoggedStatusErr.Store(nil)
		return dirtyResult{dirty, nil}, nil
	})
	res := v.(dirtyResult)
	if res.err != nil {
		return false, res.err
	}
	dirty := res.dirty

	// Store the result. Return our own observation (`dirty`), not a re-read of
	// the slot: a lost write race (InvalidateDirtyCache after singleflight started)
	// is harmless — the next call will re-run git status when TTL expires.
	g.isDirtyCache.Store(dirtyCacheState{dirty: dirty, time: time.Now()})
	return dirty, nil
}

// worktreeIsDirty reports whether the worktree at path has any staged or
// unstaged change, via go-git's Worktree.Status() — no subprocess (the
// `prefer-go-git-over-subshells` skill). status.IsClean() is true iff there
// are zero entries at all, staged or unstaged, matching `git status
// --porcelain` producing empty output. Uncached — kept for direct callers/tests
// that want a guaranteed-fresh read; dirtyCheckerFunc's default instead calls
// worktreeIsDirtyWithFS with the owning GitWorktree's gitignoreFS.
func worktreeIsDirty(path string) (bool, error) {
	return worktreeIsDirtyWithFS(path, nil)
}

// worktreeIsDirtyWithFS is worktreeIsDirty with the worktree's gitignore-pattern
// filesystem reads served from cache (see gitignoreFSCache) when cache is non-nil.
// go-git recomputes the full gitignore pattern set from scratch on every
// Worktree.Status() call — profiling showed this dominating CPU/allocations under
// load — so this is the fast path IsDirtyWithHint's cache-miss branch actually takes.
func worktreeIsDirtyWithFS(path string, cache *gitignoreFSCache) (bool, error) {
	repo, err := OpenRepo(path)
	if err != nil {
		return false, fmt.Errorf("failed to open git repo at %s: %w", path, err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		return false, fmt.Errorf("failed to get worktree at %s: %w", path, err)
	}
	worktree.Filesystem = newCachedFilesystem(worktree.Filesystem, cache)
	status, err := worktree.Status()
	if err != nil {
		return false, fmt.Errorf("failed to get worktree status at %s: %w", path, err)
	}
	return !status.IsClean(), nil
}

// IsBranchCheckedOut checks if the instance branch is currently checked out.
// Uses go-git to read HEAD directly (no subprocess).
func (g *GitWorktree) IsBranchCheckedOut() (bool, error) {
	current, err := getCurrentBranchName(g.repoPath)
	if err != nil {
		return false, fmt.Errorf("failed to get current branch: %w", err)
	}
	return current == g.branchName, nil
}

// OpenBranchURL opens the branch URL in the default browser
func (g *GitWorktree) OpenBranchURL() error {
	// Check if GitHub CLI is available
	if err := g.checkGHCLI(); err != nil {
		return err
	}

	browseCtx, browseCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer browseCancel()
	if _, err := g.runGHCommand(browseCtx, "browse", "browse", "--branch", g.branchName); err != nil {
		return fmt.Errorf("failed to open branch URL: %w", err)
	}
	return nil
}

func (g *GitWorktree) PushBranch() error {
	pushCtx, pushCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer pushCancel()
	if err := g.pushSetUpstream(pushCtx); err != nil {
		return fmt.Errorf("failed to push branch: %w", err)
	}
	return nil
}

// PRCreateOptions bundles CreatePR's arguments. Title, Body, and BaseBranch are
// all plain strings with no compiler-enforced distinction between them, so a
// transposed call (e.g. body and baseBranch swapped) would previously compile
// silently wrong — the exact smell the `primitive-obsession-checklist` skill
// exists to catch. A named field wins that transposition back at every call site.
type PRCreateOptions struct {
	// Title defaults to the branch name (with hyphens replaced by spaces) if empty.
	Title string
	Body  string
	// BaseBranch, if non-empty, is passed to `gh pr create --base`; if empty,
	// gh's own default-branch resolution is used (preserves pre-existing
	// behavior for every caller that doesn't care which branch it targets).
	BaseBranch string
}

// CreatePR creates a GitHub pull request for the current branch and returns the
// PR URL and number. If a PR already exists for the branch it is returned
// without creating a new one.
func (g *GitWorktree) CreatePR(opts PRCreateOptions) (prURL string, prNumber int, err error) {
	title, body, baseBranch := opts.Title, opts.Body, opts.BaseBranch
	if err := g.checkGHCLI(); err != nil {
		return "", 0, err
	}
	if title == "" {
		title = strings.ReplaceAll(g.branchName, "-", " ")
	}

	// Check for an existing PR on this branch first.
	existingURL, existingNumber, existsErr := g.findExistingPR()
	if existsErr == nil && existingNumber > 0 {
		return existingURL, existingNumber, nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	args := []string{"pr", "create", "--title", title, "--body", body, "--head", g.branchName}
	if baseBranch != "" {
		args = append(args, "--base", baseBranch)
	}
	out, runErr := g.runGHCommand(ctx, "pr.create", args...)
	if runErr != nil {
		// A race: PR was created between our check and now. Re-check once.
		if u, n, err2 := g.findExistingPR(); err2 == nil && n > 0 {
			return u, n, nil
		}
		return "", 0, fmt.Errorf("gh pr create failed: %s (%w)", out, runErr)
	}

	// gh pr create prints the PR URL as the last line. Some gh versions treat
	// "PR already exists for this branch" as success rather than an error (the
	// findExistingPR race-check above already covers the common case, but not
	// every gh version/timing), so out may point at a pre-existing PR.
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	prURL = strings.TrimSpace(lines[len(lines)-1])

	// Parse the number directly from the URL first — a plain string operation
	// that can't silently fail the way a second gh subprocess call can. Found
	// live: the separate `gh pr view --head` call below occasionally returned
	// empty/erroring output (its error was silently swallowed, leaving
	// prNumber at its zero value) even though prURL had already resolved
	// correctly — the resulting "PR #0" was then passed to EnablePRAutoMerge,
	// which predictably failed with "no pull requests found", so auto-merge
	// never got enabled for a PR that otherwise pushed and tracked correctly.
	if m := prNumberFromURLRe.FindStringSubmatch(prURL); m != nil {
		if n, convErr := strconv.Atoi(m[1]); convErr == nil && n > 0 {
			prNumber = n
		}
	}
	if prNumber == 0 {
		// Fallback: the URL didn't parse (unexpected format) — try the
		// original gh-view-based lookup as a last resort.
		numCtx, numCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer numCancel()
		numOut, numErr := g.runGHCommand(numCtx, "pr.view.number", "pr", "view", "--json", "number", "--jq", ".number", "--head", g.branchName)
		if numErr == nil {
			prNumber, _ = strconv.Atoi(strings.TrimSpace(string(numOut)))
		}
	}

	return prURL, prNumber, nil
}

// findExistingPR looks up an open PR for the branch. Returns (url, number, nil)
// if found, or ("", 0, err) if not found or on error.
func (g *GitWorktree) findExistingPR() (string, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := g.runGHCommand(ctx, "pr.list", "pr", "list", "--head", g.branchName,
		"--json", "number,url", "--jq", ".[0] | .number, .url")
	if err != nil || strings.TrimSpace(string(out)) == "" {
		return "", 0, fmt.Errorf("no existing PR")
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return "", 0, fmt.Errorf("unexpected output")
	}
	num, _ := strconv.Atoi(strings.TrimSpace(lines[0]))
	url := strings.TrimSpace(lines[1])
	if num == 0 {
		return "", 0, fmt.Errorf("no PR found")
	}
	return url, num, nil
}

// HasCommitsAheadOfMain reports whether this worktree's branch has at least
// one commit not present on mainBranch — i.e. whether there is genuinely
// anything to ship. Used as a pre-flight check before attempting CreatePR: a
// branch with zero commits ahead of main makes `gh pr create` fail with "No
// commits between X and Y", which is not a retryable push/PR failure (see
// BUG-063) but a signal that the item was already fully addressed elsewhere.
// Returns true (the safe, existing default: attempt PR creation as before) if
// the check itself is inconclusive — an error opening the repo, or the branch
// not existing locally — so a check failure never causes a caller to skip PR
// creation for a branch that may well need it.
func (g *GitWorktree) HasCommitsAheadOfMain(mainBranch string) (bool, error) {
	exists, ahead, err := BranchHasCommitsAhead(g.repoPath, g.branchName, mainBranch)
	if err != nil {
		return true, err
	}
	if !exists {
		return true, nil
	}
	return ahead, nil
}

// reviewInfo captures the blocking review that tripped HasBlockingReviews.
type reviewInfo struct{ author, body string }

// prFeedbackItem captures one piece of substantive PR feedback (a COMMENTED
// review or a plain comment) along with the GitHub-assigned timestamp it
// carries, so callers can compute a max-timestamp watermark for dedup.
type prFeedbackItem struct {
	author, body string
	at           time.Time
}

// substantiveFeedbackMinLen is the minimum trimmed-rune length a review/comment
// body must have to count as substantive feedback (filters bare "LGTM"-style
// noise out of the HasReviewFeedback signal).
const substantiveFeedbackMinLen = 10

// isSubstantiveFeedback reports whether body is long enough to be considered
// actionable feedback rather than noise (a bare "lgtm", empty, or whitespace-only
// body).
func isSubstantiveFeedback(body string) bool {
	return utf8.RuneCountInString(strings.TrimSpace(body)) >= substantiveFeedbackMinLen
}

// copilotReviewerLogin is the GitHub Copilot code-review bot account's login
// — the one "[bot]" account whose feedback IS meant to count toward
// HasReviewFeedback (it's this feature's motivating example). Mirrors the
// literal login RequestCopilotReview requests a review from.
const copilotReviewerLogin = "copilot-pull-request-reviewer[bot]"

// isExcludedBotAuthor reports whether login belongs to an automated bot
// account (GitHub's convention: a "[bot]" suffix, e.g. github-actions[bot],
// codecov[bot], dependabot[bot]) OTHER than Copilot's own review account.
// Without this exclusion, a long-enough recurring bot comment (a coverage
// report, a CI status summary) would pass isSubstantiveFeedback and
// repeatedly re-trigger a fix session on every push, burning the shared
// rework-cap budget on non-actionable text (pre-mortem.md #5).
func isExcludedBotAuthor(login string) bool {
	return login != copilotReviewerLogin && strings.HasSuffix(login, "[bot]")
}

// parseFeedbackTimestamp parses raw as an RFC3339 timestamp (GitHub's
// submittedAt/createdAt format), falling back to time.Now() on failure. A
// zero-valued fallback could lose to an already-persisted, later watermark
// and silently suppress detection of genuinely new feedback; time.Now() is
// guaranteed no earlier than any watermark this process could have already
// persisted, so it can only ever push LatestFeedbackAt later, never mask a
// real later item under an earlier one. fieldLabel names the source field,
// for the warning log.
func parseFeedbackTimestamp(raw, fieldLabel string) time.Time {
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		log.Warn("parsePRStatusPayload: failed to parse feedback timestamp", "field", fieldLabel, "value", raw, "err", err)
		return time.Now()
	}
	return at
}

// PRStatus holds the CI, review, and conflict state for a pull request.
type PRStatus struct {
	// CIFailing is true when at least one CI check has a terminal failure.
	CIFailing bool
	// CIPending is true when at least one check has not reached a terminal
	// conclusion yet (queued/in progress, or a legacy status still PENDING).
	// Without it, "CI still running" is indistinguishable from "no CI configured".
	CIPending bool
	// HasBlockingReviews is true when a reviewer has requested changes.
	HasBlockingReviews bool
	// HasConflicts is true when GitHub reports mergeStateStatus == "DIRTY" or
	// mergeable == "CONFLICTING" — its branch cannot be merged as-is and needs
	// a rebase. Both fields are checked (see Task 1.1.1d) because gh's
	// mergeable field has been observed returning stale data (cli/cli#9583).
	HasConflicts bool
	// IsClosed is true when the PR's state is CLOSED (rejected by a human without
	// merging) rather than OPEN or MERGED. Callers must check this before treating
	// "not merged" as "still open and healthy" — a closed PR will never merge on
	// its own no matter how long ReconcilePRPending keeps polling it.
	IsClosed bool
	// IsDraft is true when the PR is still marked draft on GitHub. Captured from
	// the same gh pr view call as everything else on this struct (no second API
	// call) so callers such as the backlog stuck-item detector (prReadyToMergeSolo)
	// can gate on it without an extra fetch.
	IsDraft bool
	// Mergeable is the raw upper-cased GitHub `mergeable` field ("MERGEABLE",
	// "CONFLICTING", or "UNKNOWN"). HasConflicts is the belt-and-suspenders
	// bool derived from this plus mergeStateStatus (see above); Mergeable is
	// exposed separately for callers (prReadyToMergeSolo) that want the literal
	// "MERGEABLE" check called out in ADR-001 rather than the inverse-of-conflict
	// approximation.
	Mergeable string
	// ApprovedCount is the number of current non-dismissed APPROVED reviews.
	ApprovedCount int
	// ChangesRequestedCount is the number of current non-dismissed
	// CHANGES_REQUESTED reviews (equivalently, len of the reviews backing
	// HasBlockingReviews — exposed as a count so callers building a
	// github.PRInfo-shaped value don't need to re-derive it from the bool).
	ChangesRequestedCount int
	// HasReviewFeedback is true when at least one substantive COMMENTED-state
	// review or substantive plain PR comment exists (Copilot's typical review
	// posture is COMMENTED, not CHANGES_REQUESTED, so this is a distinct signal
	// from HasBlockingReviews). Non-substantive feedback (bare "lgtm", empty,
	// or whitespace-only bodies) never sets this.
	HasReviewFeedback bool
	// LatestFeedbackAt is the newest GitHub-assigned submittedAt/createdAt
	// timestamp among all substantive feedback captured this call; the zero
	// value when HasReviewFeedback is false. Callers use this as the dedup
	// watermark comparison point (see ReconcilePRPending's hasNewFeedback).
	LatestFeedbackAt time.Time
	// FeedbackText is a combined human-readable summary for the fix agent.
	FeedbackText string

	failedChecks []string // unexported; captured CI failures, consumed by render()
	// failedRunIDs holds the distinct GitHub Actions run IDs behind failed
	// checks (parsed from their details URLs); checks from other CI systems
	// have no run ID and are tracked only via nonActionsFailure.
	failedRunIDs []int64
	// nonActionsFailure is true when any failed check has no Actions run ID,
	// so a rerun of the Actions runs alone could not clear CIFailing.
	nonActionsFailure bool
	blockingReviews   []reviewInfo // unexported; one entry per CHANGES_REQUESTED review
	// conflictMergeStateStatus is the raw mergeStateStatus value that tripped
	// HasConflicts; only meaningful when HasConflicts is true. A plain string
	// rather than a nil-checked pointer, since HasConflicts is already the
	// single source of truth for "is there a conflict" — render() branches on
	// HasConflicts, not on this field's zero-ness.
	conflictMergeStateStatus string
	// commentReviews holds substantive COMMENTED-state reviews — today silently
	// dropped since only CHANGES_REQUESTED feeds blockingReviews.
	commentReviews  []prFeedbackItem
	generalComments []prFeedbackItem // unexported; existing "general comments" section content, retyped to carry timestamps
}

// render assembles FeedbackText from the fields captured during evaluation,
// in a fixed order (conflict first — features.md §2A), so FeedbackText can
// never drift from the bools it's derived from. The exact "## <Section>"
// header strings emitted here are pinned by
// server/services/backlog_service_pr_fix_steer_test.go's
// TestBuildReasonSignature_HeaderStrings_MatchPRStatusRender — a wording
// change here silently changes every PR-fix-steer dedup signature's
// identity, so that test must be updated in step with any change below.
func (s *PRStatus) render() string {
	var sb strings.Builder

	if s.HasConflicts {
		sb.WriteString("## Merge conflict\n")
		fmt.Fprintf(&sb,
			"This PR's branch has merge conflicts against its base branch (mergeStateStatus=%s) "+
				"and cannot be merged as-is.\n"+
				"Rebase onto the base branch and resolve conflicts. This is not necessarily a "+
				"re-implementation of the original acceptance criteria — the PR's existing changes "+
				"are still correct, they just need to be replayed onto a moved base.\n\n"+
				"Follow these rules when resolving:\n"+
				"- Push with `git push --force-with-lease`, never `--force`. This fails safely if "+
				"the remote branch moved since you last fetched it, instead of silently discarding commits.\n"+
				"- If a conflicting file is a config file (for example `.gitignore`) and one side of "+
				"the conflict looks suspiciously short or placeholder-like compared to the other, prefer "+
				"the longer/more-complete side rather than guessing — this repo has hit real `.gitignore` "+
				"truncation incidents from automated rebases before.\n"+
				"- If you cannot confidently resolve a conflicting hunk, leave the conflict markers in "+
				"place, do not force-push, and say so clearly in your final message instead of guessing.\n"+
				"- Before finishing, run `git diff --stat` comparing your final branch against the base "+
				"branch's pre-rebase state, and paste that output verbatim into both your final report "+
				"and the PR description. Call out `.gitignore` or any other config/lockfile whose line-count "+
				"delta looks disproportionate. This rebase will force-push over the PR's existing diff, which "+
				"resets GitHub's review view — the diff-stat is the one artifact a human reviewer can check "+
				"against your summary instead of trusting it on faith.\n\n",
			s.conflictMergeStateStatus)
	}

	if len(s.failedChecks) > 0 {
		sb.WriteString("## Failing CI checks\n")
		for _, fc := range s.failedChecks {
			sb.WriteString("- " + fc + "\n")
		}
		sb.WriteString("\n")
	}

	for _, br := range s.blockingReviews {
		sb.WriteString("## Review: changes requested by @" + br.author + "\n")
		if br.body != "" {
			sb.WriteString(br.body + "\n\n")
		}
	}

	if len(s.commentReviews) > 0 {
		sb.WriteString("## Reviewer comments\n")
		for _, cr := range s.commentReviews {
			sb.WriteString("@" + cr.author + ": " + cr.body + "\n\n")
		}
	}

	if len(s.generalComments) > 0 {
		sb.WriteString("## PR comments\n")
		for _, c := range s.generalComments {
			sb.WriteString("@" + c.author + ": " + c.body + "\n\n")
		}
	}

	return sb.String()
}

// countableGeneralComments returns the subset of generalComments that count
// toward HasReviewFeedback/LatestFeedbackAt/FeedbackAuthors: substantive
// bodies from non-excluded-bot authors. commentReviews needs no equivalent
// filter here — it's already filtered to eligible entries at append time
// (see the COMMENTED case in parsePRStatusPayload).
func (s *PRStatus) countableGeneralComments() []prFeedbackItem {
	out := make([]prFeedbackItem, 0, len(s.generalComments))
	for _, gc := range s.generalComments {
		if !isSubstantiveFeedback(gc.body) || isExcludedBotAuthor(gc.author) {
			continue
		}
		out = append(out, gc)
	}
	return out
}

// FeedbackAuthors returns one author login per countable feedback item
// (COMMENTED reviews plus countableGeneralComments) captured this call — NOT
// deduplicated, so the same login appears once per item they authored.
// Callers use len() of this slice as an item count and the logins as an
// author list for a single hasNewFeedback-triggered dispatch, since a
// partially-addressed multi-item batch is otherwise silently unresolved
// forever once the dedup watermark advances past the whole batch.
func (s *PRStatus) FeedbackAuthors() []string {
	authors := make([]string, 0, len(s.commentReviews)+len(s.generalComments))
	for _, cr := range s.commentReviews {
		authors = append(authors, cr.author)
	}
	for _, gc := range s.countableGeneralComments() {
		authors = append(authors, gc.author)
	}
	return authors
}

// FailedChecks returns a copy of the human-readable "<name> FAILED (<url>)"
// entries captured for every CI check with a terminal failure on the most
// recent GetPRStatus call. Exported for stuck-item root-cause reporting
// (get_backlog_stuck_report), which needs the per-check detail URL to look
// up the failing job's log — FeedbackText only renders these into prose.
func (s *PRStatus) FailedChecks() []string {
	return append([]string(nil), s.failedChecks...)
}

// GetPRDiffFiles returns the list of file paths changed by prNumber's diff
// (`gh pr diff --name-only`), used to tell whether a failing check's test
// touches the PR's own changed files or is a pre-existing/flaky failure
// elsewhere in the repo (see get_backlog_stuck_report).
func (g *GitWorktree) GetPRDiffFiles(ctx context.Context, prNumber int) ([]string, error) {
	// kibitzer:ignore go-error-context -- matches GetPRStatus's identical unwrapped checkGHCLI error, just above
	if err := g.checkGHCLI(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	raw, err := g.runGHCommand(ctx, "pr.diff.nameonly", "pr", "diff", strconv.Itoa(prNumber), "--name-only")
	if err != nil {
		return nil, fmt.Errorf("gh pr diff failed: %s (%w)", raw, err)
	}
	var files []string
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if line != "" {
			files = append(files, line)
		}
	}
	return files, nil
}

// CheckRunRef identifies one GitHub Actions job within a run — the pair
// GetCheckRunLog needs together to fetch a single failing check's log, and
// the shape its callers parse out of a check's details URL
// (".../actions/runs/<RunID>/job/<JobID>").
type CheckRunRef struct {
	RunID string
	JobID string
}

// GetCheckRunLog fetches only the failed-step log for one CI job
// (`gh run view --job <jobID> --log-failed`), used to identify which test(s)
// actually failed inside a check GetPRStatus reported as failing.
func (g *GitWorktree) GetCheckRunLog(ctx context.Context, ref CheckRunRef) (string, error) {
	// kibitzer:ignore go-error-context -- matches GetPRStatus's identical unwrapped checkGHCLI error, above
	if err := g.checkGHCLI(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	raw, err := g.runGHCommand(ctx, "run.view.logfailed", "run", "view", ref.RunID, "--job", ref.JobID, "--log-failed")
	if err != nil {
		return "", fmt.Errorf("gh run view --log-failed failed: %s (%w)", raw, err)
	}
	return string(raw), nil
}

// GetPRStatus fetches the combined CI check status, reviewer decisions,
// mergeability, and PR comments for the given pull request number. ctx is the
// caller's context, per EnablePRAutoMerge's doc comment above.
func (g *GitWorktree) GetPRStatus(ctx context.Context, prNumber int) (*PRStatus, error) {
	if err := g.checkGHCLI(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	raw, err := g.runGHCommand(ctx, "pr.view.status", "pr", "view", strconv.Itoa(prNumber),
		"--json", "statusCheckRollup,reviews,comments,mergeable,mergeStateStatus,state,isDraft")
	if err != nil {
		return nil, fmt.Errorf("gh pr view failed: %s (%w)", raw, err)
	}

	return parsePRStatusPayload(raw)
}

// ParsePRStatusPayload parses gh pr view's combined JSON output into a
// PRStatus. Exported so callers outside this package (e.g.
// session/backlog_lifecycle_test.go's ReconcilePRPending fixtures) can build
// a *PRStatus with commentReviews/generalComments genuinely populated —
// FeedbackAuthors() depends on those unexported fields, which a struct
// literal from another package cannot set directly.
func ParsePRStatusPayload(raw []byte) (*PRStatus, error) {
	return parsePRStatusPayload(raw)
}

// isCheckInFlight reports whether a check with no terminal conclusion is still
// running (CheckRun status) or awaiting a result (legacy StatusContext state).
func isCheckInFlight(status, state string) bool {
	switch status {
	case "QUEUED", "IN_PROGRESS", "PENDING", "WAITING", "REQUESTED":
		return true
	}
	return state == "PENDING" || state == "EXPECTED"
}

// prRollupCheck is one statusCheckRollup entry of gh pr view's JSON: a CheckRun or a StatusContext.
type prRollupCheck struct {
	Typename   string `json:"__typename"`
	Name       string `json:"name"`
	Context    string `json:"context"` // for StatusContext checks
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	State      string `json:"state"` // for StatusContext checks
	DetailsURL string `json:"detailsUrl"`
	TargetURL  string `json:"targetUrl"`
}

// recordCheck folds one CI check into the failing/pending signals.
func (s *PRStatus) recordCheck(check prRollupCheck) {
	name := check.Name
	if name == "" {
		name = check.Context
	}
	// Terminal failures: FAILURE conclusion or failed state.
	conclusion := strings.ToUpper(check.Conclusion)
	state := strings.ToUpper(check.State)
	if conclusion == "FAILURE" || conclusion == "TIMED_OUT" || conclusion == "CANCELLED" ||
		state == "FAILURE" || state == "ERROR" {
		s.CIFailing = true
		url := check.DetailsURL
		if url == "" {
			url = check.TargetURL
		}
		entry := name + " FAILED"
		if url != "" {
			entry += " (" + url + ")"
		}
		s.failedChecks = append(s.failedChecks, entry)
		if id := extractActionsRunID(url); id == 0 {
			s.nonActionsFailure = true
		} else if !containsInt64(s.failedRunIDs, id) {
			s.failedRunIDs = append(s.failedRunIDs, id)
		}
		return
	}
	if conclusion == "" && isCheckInFlight(strings.ToUpper(check.Status), state) {
		s.CIPending = true
	}
}

// parsePRStatusPayload parses gh pr view's combined JSON output, evaluates
// all PR-status signals into structured fields, and renders FeedbackText
// from them. It has no I/O dependency and is directly unit-testable.
func parsePRStatusPayload(raw []byte) (*PRStatus, error) {
	var payload struct {
		StatusCheckRollup []prRollupCheck `json:"statusCheckRollup"`
		Reviews           []struct {
			State  string `json:"state"`
			Body   string `json:"body"`
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
			SubmittedAt string `json:"submittedAt"`
		} `json:"reviews"`
		Comments []struct {
			Body   string `json:"body"`
			Author struct {
				Login string `json:"login"`
			} `json:"author"`
			CreatedAt string `json:"createdAt"`
		} `json:"comments"`
		Mergeable        string `json:"mergeable"`
		MergeStateStatus string `json:"mergeStateStatus"`
		State            string `json:"state"`
		IsDraft          bool   `json:"isDraft"`
	}
	if jsonErr := json.Unmarshal(raw, &payload); jsonErr != nil {
		return nil, fmt.Errorf("parse pr status: %w", jsonErr)
	}

	status := &PRStatus{}
	status.IsClosed = strings.ToUpper(payload.State) == "CLOSED"
	status.IsDraft = payload.IsDraft
	status.Mergeable = strings.ToUpper(payload.Mergeable)

	// Evaluate mergeability first — a PR that can't even be rebased makes
	// CI/review feedback moot until it's mergeable again. Check both fields:
	// cli/cli#9583 documents gh's `mergeable` field returning stale/incorrect
	// data vs. `mergeStateStatus` for the same PR (stack.md §3), so this is a
	// belt-and-suspenders OR, not a single-field check. UNKNOWN on both fields
	// falls through to "no signal this cycle" by construction — neither
	// comparison below matches "UNKNOWN".
	mss := strings.ToUpper(payload.MergeStateStatus)
	mg := strings.ToUpper(payload.Mergeable)
	if mss == "DIRTY" || mg == "CONFLICTING" {
		status.HasConflicts = true
		status.conflictMergeStateStatus = payload.MergeStateStatus
	}

	for _, check := range payload.StatusCheckRollup {
		status.recordCheck(check)
	}

	// Evaluate reviews.
	for _, r := range payload.Reviews {
		switch strings.ToUpper(r.State) {
		case "CHANGES_REQUESTED":
			status.HasBlockingReviews = true
			status.ChangesRequestedCount++
			status.blockingReviews = append(status.blockingReviews, reviewInfo{author: r.Author.Login, body: r.Body})
		case "APPROVED":
			status.ApprovedCount++
		case "COMMENTED":
			// Excluded-bot check alongside substantiveness: without it, a
			// long-enough recurring bot COMMENTED review would repeatedly
			// re-trigger a fix session, burning the shared rework-cap budget
			// on non-actionable text (pre-mortem.md #5). Copilot's own
			// review account is explicitly exempted — it's this feature's
			// motivating example.
			if !isSubstantiveFeedback(r.Body) || isExcludedBotAuthor(r.Author.Login) {
				continue
			}
			at := parseFeedbackTimestamp(r.SubmittedAt, "submittedAt")
			status.commentReviews = append(status.commentReviews, prFeedbackItem{author: r.Author.Login, body: r.Body, at: at})
		}
	}

	// Include general PR comments as context. Every comment is captured
	// unconditionally (unchanged behavior) — substantiveness/bot filtering
	// only affects what counts toward HasReviewFeedback (below), not what
	// renders in FeedbackText.
	for _, c := range payload.Comments {
		at := parseFeedbackTimestamp(c.CreatedAt, "createdAt")
		status.generalComments = append(status.generalComments, prFeedbackItem{author: c.Author.Login, body: c.Body, at: at})
	}

	for _, cr := range status.commentReviews {
		status.HasReviewFeedback = true
		if cr.at.After(status.LatestFeedbackAt) {
			status.LatestFeedbackAt = cr.at
		}
	}
	for _, gc := range status.countableGeneralComments() {
		status.HasReviewFeedback = true
		if gc.at.After(status.LatestFeedbackAt) {
			status.LatestFeedbackAt = gc.at
		}
	}

	status.FeedbackText = status.render()
	return status, nil
}

// EnablePRAutoMerge enables GitHub auto-merge on the given PR so it merges
// automatically once required CI checks pass. Best-effort: fails silently
// when the repo does not have auto-merge enabled in its branch protection rules.
// ctx is the caller's context (timeout/cancellation and any github.CallOrigin
// tag thread through to runGHCommand) rather than a fresh context.Background().
func (g *GitWorktree) EnablePRAutoMerge(ctx context.Context, prNumber int) error {
	if err := g.checkGHCLI(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := g.runGHCommand(ctx, "pr.merge.auto", "pr", "merge", strconv.Itoa(prNumber), "--auto", "--squash")
	if err != nil {
		return fmt.Errorf("gh pr merge --auto failed: %s (%w)", out, err)
	}
	return nil
}

// RequestCopilotReview requests a GitHub Copilot code review on prNumber.
// Best-effort: fails when Copilot code review isn't enabled for the org/repo,
// or on any other gh error — callers must not fail PR creation on this error.
// Uses the legacy bot-login form (copilot-pull-request-reviewer[bot]) via
// --add-reviewer rather than the newer @copilot alias, since the literal
// login is accepted by every gh version this repo targets while the alias is
// version-gated (see plan.md's Pattern Decisions table). ctx is the caller's
// context, per EnablePRAutoMerge's doc comment above.
func (g *GitWorktree) RequestCopilotReview(ctx context.Context, prNumber int) error {
	if err := g.checkGHCLI(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := g.runGHCommand(ctx, "pr.edit.add_reviewer", "pr", "edit", strconv.Itoa(prNumber), "--add-reviewer", copilotReviewerLogin)
	if err != nil {
		return fmt.Errorf("gh pr edit --add-reviewer copilot failed: %s (%w)", out, err)
	}
	return nil
}

// ClosePR closes prNumber without merging, posting comment as an explanatory
// PR comment first. Used when a PR is discovered to be superseded (its
// branch's work already landed on main through a different path) rather than
// genuinely broken — see BUG-032. ctx is the caller's context, per
// EnablePRAutoMerge's doc comment above.
func (g *GitWorktree) ClosePR(ctx context.Context, prNumber int, comment string) error {
	if err := g.checkGHCLI(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := g.runGHCommand(ctx, "pr.close", "pr", "close", strconv.Itoa(prNumber), "--comment", comment)
	if err != nil {
		return fmt.Errorf("gh pr close failed: %s (%w)", out, err)
	}
	return nil
}

// IsPRMerged reports whether the given PR number has been merged. ctx is the
// caller's context, per EnablePRAutoMerge's doc comment above.
func (g *GitWorktree) IsPRMerged(ctx context.Context, prNumber int) (bool, error) {
	if err := g.checkGHCLI(); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := g.runGHCommand(ctx, "pr.view.state", "pr", "view", strconv.Itoa(prNumber), "--json", "state", "--jq", ".state")
	if err != nil {
		return false, fmt.Errorf("gh pr view failed: %s (%w)", out, err)
	}
	return strings.TrimSpace(string(out)) == "MERGED", nil
}

// FailedRunIDs returns the distinct GitHub Actions run IDs behind failed
// checks, and whether every failed check was an Actions check (false when any
// failure came from another CI system or carried no parseable URL).
func (s *PRStatus) FailedRunIDs() (ids []int64, allActions bool) {
	return append([]int64(nil), s.failedRunIDs...), !s.nonActionsFailure
}

func containsInt64(xs []int64, x int64) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

var actionsRunURLRe = regexp.MustCompile(`/actions/runs/(\d+)(?:/|$)`)

// extractActionsRunID returns the workflow run ID in a GitHub Actions check
// URL, or 0 when url is not one.
func extractActionsRunID(url string) int64 {
	m := actionsRunURLRe.FindStringSubmatch(url)
	if m == nil {
		return 0
	}
	id, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return 0
	}
	return id
}
