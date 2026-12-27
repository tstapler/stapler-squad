package git

// remote_commit_for_removal.go: CommitForRemoval for a worktree on a remote host. The local
// version reads and writes the worktree through go-git on this machine's disk, which would answer
// about a directory that does not exist here, so the remote version drives the host's own git.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

// remoteStageChunk bounds the paths of one `git add`, to keep the remote command line short.
const remoteStageChunk = 100

// remoteCommitTimeout bounds the whole stage, commit and verify chain, which is several round
// trips plus a commit that can run hooks, so one remoteWorktreeOpTimeout is too short for it.
const remoteCommitTimeout = 3 * time.Minute

// remoteSettingsMaxBytes caps the injected-settings read: a larger file is not injected-only.
const remoteSettingsMaxBytes = 256 << 10

func (g *GitWorktree) remoteCommitForRemoval(commitMessage string) error {
	ctx, cancel := context.WithTimeout(context.Background(), remoteCommitTimeout)
	defer cancel()
	loc := g.locate(g.worktreePath)
	be := g.gitBackend()
	if err := g.refuseRemoteSubmodules(ctx, loc); err != nil {
		return fmt.Errorf("verify commit in %s: %w", g.worktreePath, err)
	}
	st, err := be.Status(ctx, loc, backend.IntentDestructive)
	if err != nil {
		return fmt.Errorf("check for changes: %w", err)
	}
	var stage []backend.RepoPath
	for _, f := range st.Files {
		if f.Ignored || scaffoldingOrInjectedPath(string(f.Path)) {
			continue
		}
		stage = append(stage, f.Path)
		if f.OrigPath != "" {
			stage = append(stage, f.OrigPath)
		}
	}
	for chunk := range slices.Chunk(stage, remoteStageChunk) {
		if err := be.Add(ctx, loc, backend.AddRequest{Paths: chunk}); err != nil {
			return fmt.Errorf("failed to stage changes: %w", err)
		}
	}
	if len(stage) > 0 {
		if err := be.Commit(ctx, loc, backend.CommitRequest{Message: commitMessage}); err != nil && !errors.Is(err, backend.ErrNothingToCommit) {
			return fmt.Errorf("failed to commit changes: %w", err)
		}
	}
	g.InvalidateDirtyCache()
	return g.verifyRemoteNothingLost(ctx, loc)
}

// scaffoldingOrInjectedPath is a path that is never committed: automation scaffolding and the
// session's injected settings file.
func scaffoldingOrInjectedPath(rel string) bool {
	return isInjectedSettingsPath(rel) ||
		slices.ContainsFunc(ScaffoldingExcludePatterns, func(p string) bool { return scaffoldingPatternMatches(rel, p) })
}

// verifyRemoteNothingLost fails when removing the worktree would still lose something: any
// change left after the commit other than scaffolding, or an injected settings file that holds
// nothing but injected hooks.
func (g *GitWorktree) verifyRemoteNothingLost(ctx context.Context, loc backend.RepoLocation) error {
	st, err := g.gitBackend().Status(ctx, loc, backend.IntentDestructive)
	if err != nil {
		return fmt.Errorf("verify commit in %s: %w", g.worktreePath, err)
	}
	for _, f := range st.Files {
		rel := string(f.Path)
		switch {
		case f.Ignored:
		case isInjectedSettingsPath(rel):
			if !g.remoteInjectedOnly(ctx, f) {
				return fmt.Errorf("%s%s: %w", g.worktreePath, describeKept(rel), ErrUncommittedAfterCommit)
			}
		case scaffoldingOrInjectedPath(rel):
		default:
			return fmt.Errorf("%s%s: %w", g.worktreePath, describeKept(rel), ErrUncommittedAfterCommit)
		}
	}
	return nil
}

// remoteInjectedOnly reports whether an untracked settings file holds only injected hooks. A
// tracked one answers false: telling its user content apart takes the committed blob.
func (g *GitWorktree) remoteInjectedOnly(ctx context.Context, f backend.FileStatus) bool {
	if !f.Untracked {
		return false
	}
	data, err := g.commandRunner().Run(ctx, "", "head", "-c", strconv.Itoa(remoteSettingsMaxBytes+1), "--", path.Join(g.worktreePath, string(f.Path)))
	if err != nil || len(data) > remoteSettingsMaxBytes {
		return false
	}
	user, err := parseUserSettings(data)
	return err == nil && user.injected && len(user.value) == 0
}

// refuseRemoteSubmodules fails when the remote worktree has a submodule: whether removing it
// would delete an unpushed submodule commit is checked locally through go-git, which cannot see
// a remote disk, so any submodule keeps the worktree.
func (g *GitWorktree) refuseRemoteSubmodules(ctx context.Context, loc backend.RepoLocation) error {
	runner := g.commandRunner()
	subs, err := g.gitBackend().ListSubmodules(ctx, loc)
	if err != nil {
		return fmt.Errorf("list remote submodules: %w", err)
	}
	if len(subs) > 0 {
		return fmt.Errorf("remote submodule %q cannot be verified as pushed: %w", string(subs[0]), ErrUncommittedAfterCommit)
	}
	gitDir, err := g.gitBackend().GitDir(ctx, loc)
	if err != nil {
		return fmt.Errorf("find remote git dir: %w", err)
	}
	modules, err := runner.Run(ctx, "", "ls", "-A", "--", path.Join(string(gitDir), "modules"))
	if err != nil {
		if _, isExit := exitStatusOf(err); isExit {
			return nil // no modules directory
		}
		return fmt.Errorf("list remote submodule git dirs: %w", err)
	}
	if strings.TrimSpace(string(modules)) != "" {
		return fmt.Errorf("remote submodule git dirs cannot be verified as pushed: %w", ErrUncommittedAfterCommit)
	}
	return nil
}

// remoteCheckSubmoduleGitDirs is CheckSubmoduleGitDirs for a remote worktree.
func (g *GitWorktree) remoteCheckSubmoduleGitDirs() error {
	exists, err := g.DirExists()
	if err != nil {
		return fmt.Errorf("check submodules in %s: %w", g.worktreePath, err)
	}
	if !exists {
		return nil // nothing to lose
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	if err := g.refuseRemoteSubmodules(ctx, g.locate(g.worktreePath)); err != nil {
		return fmt.Errorf("check submodules in %s: %w", g.worktreePath, err)
	}
	return nil
}
