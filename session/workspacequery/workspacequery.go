// Package workspacequery answers read-only questions about a session's repository: which VCS it
// uses, what it can switch to, and whether a path is acceptable. Callers pass the repository
// path in, so nothing here reads session state or takes a lock.
package workspacequery

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session/vcs"
)

// VCSInfo contains version control information for a session.
type VCSInfo struct {
	// VCSType is "jj" or "git"
	VCSType string
	// HasJJ indicates if JJ is available
	HasJJ bool
	// HasGit indicates if Git is available
	HasGit bool
	// IsColocated indicates if this is a JJ+Git colocated repo
	IsColocated bool
	// RepoPath is the repository root path
	RepoPath string
	// CurrentBookmark is the current branch/bookmark name
	CurrentBookmark string
	// CurrentRevision is the current revision (short ID)
	CurrentRevision string
	// HasUncommittedChanges indicates if there are uncommitted changes
	HasUncommittedChanges bool
	// ModifiedFileCount is the count of modified/added/deleted files
	ModifiedFileCount int
}

// AvailableTargets contains the available workspace switch targets.
type AvailableTargets struct {
	VCSType         string
	Bookmarks       []BookmarkTarget
	RecentRevisions []RevisionTarget
	Worktrees       []WorktreeTarget
}

// BookmarkTarget represents a bookmark/branch as a switch target.
type BookmarkTarget struct {
	Name       string
	RevisionID string
	IsRemote   bool
}

// RevisionTarget represents a revision as a switch target.
type RevisionTarget struct {
	ID          string
	ShortID     string
	Description string
	Author      string
	Timestamp   time.Time
	IsCurrent   bool
}

// WorktreeTarget represents a worktree as a switch target.
type WorktreeTarget struct {
	Name       string
	Path       string
	Bookmark   string
	RevisionID string
	IsCurrent  bool
}

// ValidatePath rejects a relative path that climbs out of the user's home directory with "..".
// A path outside repoRoot only logs a warning, because users may navigate freely.
func ValidatePath(targetPath, repoRoot string) error {
	absPath, err := filepath.Abs(filepath.Clean(targetPath))
	if err != nil {
		return fmt.Errorf("failed to resolve path: %w", err)
	}
	absRepo, err := filepath.Abs(repoRoot)
	if err != nil {
		return fmt.Errorf("failed to resolve repo path: %w", err)
	}
	if !strings.HasPrefix(absPath, absRepo) {
		log.Warn("path is outside repository root", "path", absPath, "repo", absRepo)
	}
	if strings.Contains(targetPath, "..") && !filepath.IsAbs(targetPath) {
		homeDir, _ := os.UserHomeDir()
		if homeDir != "" && !strings.HasPrefix(absPath, homeDir) {
			return fmt.Errorf("path traversal outside home directory not allowed: %s", targetPath)
		}
	}
	return nil
}

// Describe reports the VCS at repoPath. Branch and status fields stay empty when the VCS client
// cannot answer.
func Describe(repoPath string) (*VCSInfo, error) {
	if repoPath == "" {
		return nil, fmt.Errorf("no repository path available")
	}

	hasJJ, hasGit, isColocated := vcs.GetVCSInfo(repoPath)
	info := &VCSInfo{HasJJ: hasJJ, HasGit: hasGit, IsColocated: isColocated, RepoPath: repoPath}

	if vcsClient, err := vcs.Detect(repoPath); err == nil {
		info.VCSType = string(vcsClient.Type())
		if bookmark, err := vcsClient.GetCurrentBookmark(); err == nil {
			info.CurrentBookmark = bookmark
		}
		if rev, err := vcsClient.GetCurrentRevision(); err == nil {
			info.CurrentRevision = rev.ShortID
		}
		if status, err := vcsClient.GetStatus(); err == nil {
			info.HasUncommittedChanges = status.HasChanges
			info.ModifiedFileCount = status.ModifiedFiles + status.AddedFiles + status.DeletedFiles
		}
	}
	return info, nil
}

// ListTargets returns the local bookmarks, the ten most recent revisions and the worktrees at
// repoPath. It creates repoPath when missing, so VCS detection has a directory to inspect.
func ListTargets(repoPath string) (*AvailableTargets, error) {
	if repoPath == "" {
		return nil, fmt.Errorf("no repository path available")
	}
	if err := os.MkdirAll(repoPath, 0750); err != nil {
		return nil, fmt.Errorf("failed to create repository directory: %w", err)
	}

	vcsClient, err := vcs.Detect(repoPath)
	if err != nil {
		return nil, fmt.Errorf("failed to detect VCS: %w", err)
	}
	targets := &AvailableTargets{VCSType: string(vcsClient.Type())}

	if bookmarks, err := vcsClient.ListBookmarks(); err == nil {
		for _, b := range bookmarks {
			if !b.IsRemote {
				targets.Bookmarks = append(targets.Bookmarks, BookmarkTarget{Name: b.Name, RevisionID: b.RevisionID, IsRemote: b.IsRemote})
			}
		}
	}
	if revisions, err := vcsClient.ListRecentRevisions(10); err == nil {
		for _, r := range revisions {
			targets.RecentRevisions = append(targets.RecentRevisions, RevisionTarget{
				ID: r.ID, ShortID: r.ShortID, Description: r.Description, Author: r.Author, Timestamp: r.Timestamp, IsCurrent: r.IsCurrent,
			})
		}
	}
	if worktrees, err := vcsClient.ListWorktrees(); err == nil {
		for _, wt := range worktrees {
			targets.Worktrees = append(targets.Worktrees, WorktreeTarget{
				Name: wt.Name, Path: wt.Path, Bookmark: wt.Bookmark, RevisionID: wt.RevisionID, IsCurrent: wt.IsCurrent,
			})
		}
	}
	return targets, nil
}
