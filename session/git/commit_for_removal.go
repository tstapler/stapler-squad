package git

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"

	"github.com/tstapler/stapler-squad/session/git/native"
)

// ErrUncommittedAfterCommit means a commit left content behind that removing the worktree
// would destroy.
var ErrUncommittedAfterCommit = errors.New("worktree still holds uncommitted content after commit; keeping it")

// CommitForRemoval commits the worktree and then confirms that removing it loses nothing,
// first saving aside any settings that git ignores.
func (g *GitWorktree) CommitForRemoval(commitMessage string) error {
	if g.IsRemote() {
		return g.remoteCommitForRemoval(commitMessage)
	}
	return g.localCommitForRemoval(commitMessage)
}

func (g *GitWorktree) localCommitForRemoval(commitMessage string) error {
	if err := g.CommitChanges(commitMessage); err != nil {
		return err
	}
	path := g.GetWorktreePath()
	submodules, err := verifiedSubmodules(path)
	if err == nil {
		err = verifyModuleGitDirs(path)
	}
	if err != nil {
		return fmt.Errorf("verify commit in %s: %w", path, err)
	}
	var kept string // the first path found that removal would lose
	aside := map[string][]byte{}
	left, err := native.IsDirtyFastExcept(path, &g.gitignoreFS, &g.headTreeCache, func(rel string) bool {
		if isWithinAny(rel, submodules) || isExpendableAfterCommit(path, rel) {
			return true
		}
		if data, ok := settingsToSetAside(path, rel); ok {
			aside[rel] = data
			return true
		}
		kept = rel
		return false
	})
	if err != nil {
		return fmt.Errorf("verify commit in %s: %w", path, err)
	}
	if left {
		return fmt.Errorf("%s%s: %w", path, describeKept(kept), ErrUncommittedAfterCommit)
	}
	if err := g.setSettingsAside(aside); err != nil {
		return fmt.Errorf("%s: save ignored settings: %w: %w", path, err, ErrUncommittedAfterCommit)
	}
	return nil
}

// CheckSubmoduleGitDirs fails when removing this worktree would delete a submodule commit
// that is on no remote. A clean worktree can still hold one, in a submodule it no longer
// checks out.
func (g *GitWorktree) CheckSubmoduleGitDirs() error {
	if g.IsRemote() {
		return g.remoteCheckSubmoduleGitDirs()
	}
	if err := verifyModuleGitDirs(g.GetWorktreePath()); err != nil {
		return fmt.Errorf("check submodules in %s: %w", g.GetWorktreePath(), err)
	}
	return nil
}

// describeKept names the path blocking removal; rel is empty for a staged difference.
func describeKept(rel string) string {
	switch {
	case rel == "":
		return ""
	case isInjectedSettingsPath(rel):
		return fmt.Sprintf(": %s holds content that could be neither committed nor saved aside; fix its JSON, or move or delete it", rel)
	}
	return ": " + rel
}

// isExpendableAfterCommit reports whether a path may still differ once everything has been
// committed: automation scaffolding, injected hooks, or a file whose bytes match the index
// (only its timestamp moved).
func isExpendableAfterCommit(worktreePath, rel string) bool {
	if slices.ContainsFunc(ScaffoldingExcludePatterns, func(p string) bool { return scaffoldingPatternMatches(rel, p) }) {
		return true
	}
	return differsOnlyByInjectedHooks(worktreePath, rel) || matchesIndex(worktreePath, rel)
}

func matchesIndex(worktreePath, rel string) bool {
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
	data, err := os.ReadFile(filepath.Join(worktreePath, filepath.FromSlash(rel)))
	if err != nil {
		return false
	}
	indexed, err := readBlob(repo, entry.Hash)
	return err == nil && bytes.Equal(indexed, data)
}

func isWithinAny(rel string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(dir string) bool { return rel == dir || strings.HasPrefix(rel, dir+"/") })
}

// verifiedSubmodules returns the gitlink paths of the worktree at root, all of which hold
// nothing a removal would lose. It fails, naming the path, on the first that does.
func verifiedSubmodules(root string) ([]string, error) {
	repo, err := OpenRepo(root)
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, fmt.Errorf("read git index: %w", err)
	}
	var paths []string
	for _, e := range idx.Entries {
		if e.Mode != filemode.Submodule {
			continue
		}
		if err := verifySubmodule(filepath.Join(root, filepath.FromSlash(e.Name)), e.Hash); err != nil {
			return nil, fmt.Errorf("submodule %s: %w", e.Name, err)
		}
		paths = append(paths, e.Name)
	}
	return paths, nil
}

// verifySubmodule passes a submodule directory that is absent or empty, or a clean checkout
// of exactly the commit the gitlink records whose local commits are all on a remote: its git
// dir is removed with the worktree.
func verifySubmodule(dir string, gitlink plumbing.Hash) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read directory: %w", err)
	}
	if !slices.ContainsFunc(entries, func(e os.DirEntry) bool { return e.Name() == ".git" }) {
		if len(entries) > 0 {
			return fmt.Errorf("holds files but no repository: %w", ErrUncommittedAfterCommit)
		}
		return nil
	}
	repo, err := OpenRepo(dir)
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return verifyNeverCheckedOut(repo, len(entries))
	}
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}
	if head.Hash() != gitlink {
		return fmt.Errorf("HEAD %s is not the recorded commit %s: %w", head.Hash(), gitlink, ErrUncommittedAfterCommit)
	}
	nested, err := verifiedSubmodules(dir)
	if err != nil {
		return err
	}
	dirty, err := native.IsDirtyFastExcept(dir, nil, nil, func(rel string) bool {
		return isWithinAny(rel, nested) || matchesIndex(dir, rel)
	})
	if err != nil {
		return fmt.Errorf("check for changes: %w", err)
	}
	if dirty {
		return fmt.Errorf("has uncommitted changes: %w", ErrUncommittedAfterCommit)
	}
	return verifyPushed(repo, head.Hash())
}

// verifyModuleGitDirs checks every submodule git dir that removing a linked worktree
// deletes, including those whose directory was deinitialized or deleted.
func verifyModuleGitDirs(worktreePath string) error {
	gitDir, commonDir, err := gitDirsOf(worktreePath)
	if err != nil {
		return err
	}
	if gitDir == commonDir {
		return nil
	}
	return verifyModuleGitDirsUnder(filepath.Join(gitDir, "modules"))
}

// verifyModuleGitDirsUnder walks a modules directory; a submodule's name may contain slashes.
func verifyModuleGitDirsUnder(root string) error {
	return filepath.WalkDir(root, func(dir string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist) && dir == root:
			return nil
		case err != nil:
			return fmt.Errorf("read submodule git dirs: %w", err)
		case !d.IsDir() || !isGitDir(dir):
			return nil
		}
		name := strings.TrimPrefix(dir, root+string(filepath.Separator))
		if err := verifyModuleGitDir(dir); err != nil {
			return fmt.Errorf("submodule git dir %s: %w", name, err)
		}
		if err := verifyModuleGitDirsUnder(filepath.Join(dir, "modules")); err != nil {
			return err
		}
		return fs.SkipDir
	})
}

func isGitDir(dir string) bool {
	for _, name := range []string{"HEAD", "objects"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return false
		}
	}
	return true
}

func verifyModuleGitDir(dir string) error {
	repo, err := native.OpenGitDir(dir)
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return verifyNeverCheckedOut(repo, 0)
	}
	if err != nil {
		return fmt.Errorf("resolve HEAD: %w", err)
	}
	return verifyPushed(repo, head.Hash())
}

// verifyNeverCheckedOut passes the repository that go-git's add leaves in a submodule
// directory nobody initialized: no HEAD, nothing but .git, no refs and nothing staged.
func verifyNeverCheckedOut(repo *git.Repository, entries int) error {
	if entries > 1 {
		return fmt.Errorf("holds files but has no commit: %w", ErrUncommittedAfterCommit)
	}
	refs, err := repo.References()
	if err != nil {
		return fmt.Errorf("list refs: %w", err)
	}
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Type() == plumbing.HashReference {
			return fmt.Errorf("%s holds commits but HEAD does not: %w", ref.Name(), ErrUncommittedAfterCommit)
		}
		return nil
	})
	if err != nil {
		return err
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return fmt.Errorf("read git index: %w", err)
	}
	if len(idx.Entries) > 0 {
		return fmt.Errorf("has staged changes: %w", ErrUncommittedAfterCommit)
	}
	return nil
}

// verifyPushed fails when HEAD, a local branch or the stash holds a commit that no
// remote-tracking ref reaches.
func verifyPushed(repo *git.Repository, head plumbing.Hash) error {
	refs, err := repo.References()
	if err != nil {
		return fmt.Errorf("list refs: %w", err)
	}
	local := map[plumbing.Hash]plumbing.ReferenceName{head: plumbing.HEAD}
	var queue []plumbing.Hash
	err = refs.ForEach(func(ref *plumbing.Reference) error {
		switch name := ref.Name(); {
		case ref.Type() != plumbing.HashReference:
		case name.IsRemote():
			queue = append(queue, ref.Hash())
		case name.IsBranch(), name == "refs/stash":
			local[ref.Hash()] = name
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("list refs: %w", err)
	}
	// A shallow boundary commit arrived by fetch, even if no remote ref reaches it.
	shallow, err := repo.Storer.Shallow()
	if err != nil {
		return fmt.Errorf("read shallow commits: %w", err)
	}
	for _, hash := range shallow {
		delete(local, hash)
	}
	seen := map[plumbing.Hash]bool{}
	for len(queue) > 0 && len(local) > 0 {
		hash := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[hash] {
			continue
		}
		seen[hash] = true
		delete(local, hash)
		commit, err := repo.CommitObject(hash)
		if errors.Is(err, plumbing.ErrObjectNotFound) {
			continue // beyond a shallow boundary
		}
		if err != nil {
			return fmt.Errorf("read commit %s: %w", hash, err)
		}
		queue = append(queue, commit.ParentHashes...)
	}
	for hash, name := range local {
		return fmt.Errorf("%s holds commit %s that is on no remote: %w", name, hash, ErrUncommittedAfterCommit)
	}
	return nil
}
