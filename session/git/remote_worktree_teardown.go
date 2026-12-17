package git

// remote_worktree_teardown.go: closing a remote session removes its worktree, prunes the
// repository and deletes the merged branch on the remote host. The local go-git removal would act
// on this machine's disk and report success while the remote worktree stayed.

import (
	"context"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/git/backend"
)

func (g *GitWorktree) remoteOps() *RemoteWorktreeOps {
	return NewRemoteWorktreeOps(g.commandRunner(), WithGitBackend(g.gitBackend()))
}

// removeRemote removes the worktree directory on the remote host (`git worktree remove --force`).
// A directory that is already gone counts as removed.
func (g *GitWorktree) removeRemote() error {
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	err := g.remoteOps().RemoveWorktree(ctx, RemoteWorktree{RepoPath: g.repoPath, WorktreePath: g.worktreePath})
	if err == nil {
		return nil
	}
	if exists, existsErr := g.DirExists(); existsErr == nil && !exists {
		return nil
	}
	return err
}

// pruneRemote is `git worktree prune` against the remote repository.
func (g *GitWorktree) pruneRemote() error {
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	return g.gitBackend().PruneWorktrees(ctx, g.locate(g.repoPath))
}

// deleteRemoteBranchIfMerged is `git branch -d`: it removes the session's branch only when git
// considers it merged, so a branch holding commits that exist nowhere else is kept, matching the
// local Cleanup's rule that teardown never destroys unmerged work.
func (g *GitWorktree) deleteRemoteBranchIfMerged() {
	if g.branchName == "" || g.branchName == "unknown" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	err := g.gitBackend().DeleteBranch(ctx, g.locate(g.repoPath), backend.DeleteBranchRequest{Name: backend.BranchName(g.branchName)})
	if err != nil {
		log.Info("remote branch kept after teardown (unmerged or already gone)", "branch", g.branchName, "err", err)
	}
}
