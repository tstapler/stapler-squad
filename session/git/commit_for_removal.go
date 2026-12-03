package git

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/go-git/go-git/v5/plumbing/filemode"

	"github.com/tstapler/stapler-squad/session/git/native"
)

// ErrUncommittedAfterCommit means a commit left content behind that removing the worktree
// would destroy.
var ErrUncommittedAfterCommit = errors.New("worktree still holds uncommitted content after commit; keeping it")

// CommitForRemoval commits the worktree and then confirms that removing it loses nothing.
func (g *GitWorktree) CommitForRemoval(commitMessage string) error {
	if err := g.CommitChanges(commitMessage); err != nil {
		return err
	}
	path := g.GetWorktreePath()
	var kept string // the first path found that removal would lose
	left, err := native.IsDirtyFastExcept(path, &g.gitignoreFS, &g.headTreeCache, func(rel string) bool {
		expendable := isExpendableAfterCommit(path, rel)
		if !expendable {
			kept = rel
		}
		return expendable
	})
	if err != nil {
		return fmt.Errorf("verify commit in %s: %w", path, err)
	}
	if left {
		return fmt.Errorf("%s%s: %w", path, describeKept(kept), ErrUncommittedAfterCommit)
	}
	return nil
}

// describeKept names the path blocking removal; rel is empty for a staged difference.
func describeKept(rel string) string {
	switch {
	case rel == "":
		return ""
	case isInjectedSettingsPath(rel):
		return fmt.Sprintf(": %s holds content that was not committed (git ignores it, or it could not be committed); move it, delete it or `git add -f` and commit it", rel)
	}
	return ": " + rel
}

// isExpendableAfterCommit reports whether a path may still differ once everything has been
// committed: automation scaffolding, injected hooks, a file whose bytes match the index
// (only its timestamp moved), or a submodule, which a commit here never carries.
func isExpendableAfterCommit(worktreePath, rel string) bool {
	if slices.ContainsFunc(ScaffoldingExcludePatterns, func(p string) bool { return scaffoldingPatternMatches(rel, p) }) {
		return true
	}
	if differsOnlyByInjectedHooks(worktreePath, rel) {
		return true
	}
	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return false
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return false
	}
	entry, err := idx.Entry(rel)
	if err != nil {
		return false
	}
	if entry.Mode == filemode.Submodule {
		return true
	}
	data, err := os.ReadFile(filepath.Join(worktreePath, filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	indexed, err := readBlob(repo, entry.Hash)
	return err == nil && bytes.Equal(indexed, data)
}
