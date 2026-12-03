package git

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/index"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// untrackMu serializes UntrackScaffolding's index read-modify-write per worktree
// path. go-git's Storer.Index()/SetIndex() don't participate in git's own
// index.lock protocol, so two concurrent UntrackScaffolding calls on the same
// worktree (e.g. CommitChanges and QuickCommitPush racing on the same path) could
// otherwise read-modify-write the index non-atomically and drop each other's
// changes. This only serializes callers of UntrackScaffolding against each
// other — it doesn't (and can't, from here) coordinate with a concurrent git CLI
// subprocess touching the same index outside this package.
var untrackMu sync.Map // map[string]*sync.Mutex, key = worktreePath

func lockForWorktree(worktreePath string) *sync.Mutex {
	mu, _ := untrackMu.LoadOrStore(worktreePath, &sync.Mutex{})
	return mu.(*sync.Mutex)
}

// ScaffoldingExcludePatterns are the git exclude patterns for files stapler-squad
// writes into worktrees (backlog automation scaffolding, build output) that must
// never be committed to the target repo, even if they were already tracked in
// that branch's history. This is the single source of truth: consumed by the
// worktree-write side (session.addWorktreeExcludes, session.selfHealWorktreeScaffolding),
// the commit/push staging guard (StageAllExceptScaffolding below), and
// QuickCommitPush (server/services/unfinished_work_service.go). Keep in sync
// with .gitignore — session/git/scaffolding_test.go asserts they match.
var ScaffoldingExcludePatterns = []string{
	".backlog-context.md",
	".claude/commands/backlog/",
	"web-app/.out-tmp-*",
	"web-app/.build/",
}

// UntrackScaffolding removes any git index entry matching patterns (git-rm-cached
// semantics: the working-tree file is left alone, only the index entry is dropped)
// and returns the list of paths it untracked. Uses go-git directly against the
// index rather than shelling out to `git rm --cached`, per
// the `prefer-go-git-over-subshells` skill.
//
// Returns (nil, nil) — not an error — when worktreePath isn't a git repository at
// all (e.g. a directory-mode session with no git backing), matching the
// best-effort, non-fatal handling the rest of this package uses for that case.
func UntrackScaffolding(worktreePath string, patterns []string) ([]string, error) {
	mu := lockForWorktree(worktreePath)
	mu.Lock()
	defer mu.Unlock()

	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return nil, nil
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return nil, fmt.Errorf("read git index: %w", err)
	}

	var toRemove []string
	for _, e := range idx.Entries {
		for _, p := range patterns {
			if scaffoldingPatternMatches(e.Name, p) {
				toRemove = append(toRemove, e.Name)
				break
			}
		}
	}
	if len(toRemove) == 0 {
		return nil, nil
	}

	for _, name := range toRemove {
		if _, rmErr := idx.Remove(name); rmErr != nil {
			return nil, fmt.Errorf("remove %s from index: %w", name, rmErr)
		}
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		return nil, fmt.Errorf("write git index: %w", err)
	}
	return toRemove, nil
}

// injectedSettingsFile is rewritten in session worktrees to wire stapler-squad's hooks.
const injectedSettingsFile = ".claude/settings.local.json"

// unstageInjectedSettings makes the index keep HEAD's version of every injected settings
// file (dropping it when HEAD has none). Unlike UntrackScaffolding it never records a
// deletion, so a repo that tracks the file keeps its committed content.
func unstageInjectedSettings(worktreePath string) error {
	mu := lockForWorktree(worktreePath)
	mu.Lock()
	defer mu.Unlock()

	repo, err := OpenRepo(worktreePath)
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}
	idx, err := repo.Storer.Index()
	if err != nil {
		return fmt.Errorf("read git index: %w", err)
	}
	headTree, err := headTreeOf(repo)
	if err != nil {
		return err
	}

	var drop []string
	changed := false
	for _, e := range idx.Entries {
		if e.Name != injectedSettingsFile && !strings.HasSuffix(e.Name, "/"+injectedSettingsFile) {
			continue
		}
		committed, err := headTree.FindEntry(e.Name)
		if err != nil && !errors.Is(err, object.ErrEntryNotFound) && !errors.Is(err, object.ErrDirectoryNotFound) {
			return fmt.Errorf("look up %s in HEAD: %w", e.Name, err)
		}
		switch {
		case committed == nil:
			drop = append(drop, e.Name)
		case committed.Hash != e.Hash || committed.Mode != e.Mode:
			// Zeroed stat data makes git re-read the file instead of trusting the entry.
			*e = index.Entry{Name: e.Name, Hash: committed.Hash, Mode: committed.Mode}
			changed = true
		}
	}
	for _, name := range drop {
		if _, err := idx.Remove(name); err != nil {
			return fmt.Errorf("remove %s from index: %w", name, err)
		}
	}
	if !changed && len(drop) == 0 {
		return nil
	}
	if err := repo.Storer.SetIndex(idx); err != nil {
		return fmt.Errorf("write git index: %w", err)
	}
	return nil
}

// headTreeOf returns HEAD's tree, or an empty one on a repository with no commits yet.
func headTreeOf(repo *git.Repository) (*object.Tree, error) {
	head, err := repo.Head()
	if errors.Is(err, plumbing.ErrReferenceNotFound) {
		return &object.Tree{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("resolve HEAD: %w", err)
	}
	commit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return nil, fmt.Errorf("read HEAD commit: %w", err)
	}
	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("read HEAD tree: %w", err)
	}
	return tree, nil
}

// scaffoldingPatternMatches reports whether entryName (a git index path, always
// forward-slash-separated regardless of OS) matches exclude pattern p. Patterns
// ending in "/" match any entry under that directory tree; a trailing "*" matches
// any path with that prefix (the Bun temp output dirs carry a random suffix);
// other patterns match the full path exactly.
func scaffoldingPatternMatches(entryName, p string) bool {
	if prefix, ok := strings.CutSuffix(p, "*"); ok {
		return strings.HasPrefix(entryName, prefix)
	}
	if strings.HasSuffix(p, "/") {
		return strings.HasPrefix(entryName, p)
	}
	return entryName == p
}
