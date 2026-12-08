package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/gitprovider"
)

// authoringReflogActions are the branch-reflog actions that create a commit on the
// branch. Fast-forwards, resets, pulls and merges only move it onto existing work.
var authoringReflogActions = []string{"commit:", "commit (amend):", "commit (initial):", "commit (merge):", "commit (cherry-pick):", "cherry-pick:", "revert:", "am:"} //nolint:gochecknoglobals read-only table

// CountAuthoredCommits counts the commits in baseSHA..headSHA that are not yet on
// defaultBranch (local or origin), plus those branch's reflog shows were created
// on it. A plain base..head count is wrong after `git merge main` fast-forwards
// the branch, which pulls in only other people's commits. Unmerged commits taken
// from another branch are counted until they land. Once landed, only reflog
// entries count, so rebased or go-git-made commits (no reflog) are missed, as are
// commits beyond ListShippedCommits' cap.
func CountAuthoredCommits(ctx context.Context, repoPath, branch, defaultBranch, baseSHA, headSHA string) (int, error) {
	commits, _, err := ListShippedCommits(ctx, repoPath, baseSHA, headSHA)
	if err != nil {
		return 0, fmt.Errorf("list commits of %s: %w", branch, err)
	}
	if branch == "" || branch == defaultBranch {
		return len(commits), nil
	}
	unmerged, err := commitsNotOnBranch(ctx, repoPath, defaultBranch, headSHA)
	if err != nil {
		return 0, fmt.Errorf("list unmerged commits of %s: %w", branch, err)
	}
	created, err := commitsCreatedOnBranch(ctx, repoPath, branch)
	if err != nil {
		return 0, fmt.Errorf("list commits created on %s: %w", branch, err)
	}
	n := 0
	for _, c := range commits {
		if unmerged[c.SHA] || created[c.SHA] {
			n++
		}
	}
	return n, nil
}

// commitsNotOnBranch returns the commits reachable from headSHA that neither the
// local nor the origin ref of branch contains.
func commitsNotOnBranch(ctx context.Context, repoPath, branch, headSHA string) (map[string]bool, error) {
	repo, err := OpenRepo(repoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open git repo at %s: %w", repoPath, err)
	}
	var result map[string]bool
	for _, name := range []plumbing.ReferenceName{plumbing.NewBranchReferenceName(branch), plumbing.NewRemoteReferenceName("origin", branch)} {
		ref, refErr := repo.Reference(name, true)
		if errors.Is(refErr, plumbing.ErrReferenceNotFound) {
			continue
		}
		if refErr != nil {
			return nil, fmt.Errorf("failed to resolve ref %s: %w", name, refErr)
		}
		commits, _, listErr := ListShippedCommits(ctx, repoPath, ref.Hash().String(), headSHA)
		if listErr != nil {
			return nil, fmt.Errorf("list commits missing from %s: %w", name, listErr)
		}
		missing := make(map[string]bool, len(commits))
		for _, c := range commits {
			if result == nil || result[c.SHA] {
				missing[c.SHA] = true
			}
		}
		result = missing
	}
	if result == nil {
		return nil, fmt.Errorf("branch %q not found in %s", branch, repoPath)
	}
	return result, nil
}

// commitsCreatedOnBranch reads branch's reflog, which linked worktrees share
// through the common git dir. A missing reflog yields an empty set.
func commitsCreatedOnBranch(ctx context.Context, repoPath, branch string) (map[string]bool, error) {
	commonDir, err := gitprovider.Backend().CommonDir(ctx, backend.Local{Root: backend.RepoRoot(repoPath)})
	if err != nil {
		return nil, fmt.Errorf("failed to locate git dir of %s: %w", repoPath, err)
	}
	f, err := os.Open(filepath.Join(string(commonDir), "logs", "refs", "heads", filepath.FromSlash(branch)))
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read reflog of %s: %w", branch, err)
	}
	defer func() { _ = f.Close() }()

	created := map[string]bool{}
	scanner := bufio.NewScanner(f)
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		// "<old> <new> <identity> <time> <tz>\t<action>: <subject>"
		head, action, ok := strings.Cut(scanner.Text(), "\t")
		fields := strings.Fields(head)
		if !ok || len(fields) < 2 {
			continue
		}
		for _, prefix := range authoringReflogActions {
			if strings.HasPrefix(action, prefix) {
				created[fields[1]] = true
				break
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("failed to read reflog of %s: %w", branch, err)
	}
	return created, nil
}
