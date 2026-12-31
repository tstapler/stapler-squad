package pathcomplete

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	sessionv1 "github.com/tstapler/stapler-squad/gen/proto/go/session/v1"
	"github.com/tstapler/stapler-squad/session/git/backend"
	"github.com/tstapler/stapler-squad/session/gitprovider"

	"connectrpc.com/connect"

	"github.com/tstapler/stapler-squad/server/services/fsops"
)

const (
	pathCompletionDefaultMax = 100
	pathCompletionHardMax    = 500
	pathCompletionTimeout    = 2 * time.Second
	// listWorktreesTimeout is longer than pathCompletionTimeout: `git worktree
	// list` stats every registered worktree (not just one path), so it scales
	// with how many worktrees the repo has and is more exposed to transient
	// disk/CPU contention from concurrently-running tests or other git
	// subprocesses. Under normal conditions this command completes in tens of
	// milliseconds even for repos with dozens of worktrees (it just reads
	// `.git/worktrees/*` admin files, no history walk); a genuinely hung git
	// process (e.g. blocked on an index.lock held by another process) doesn't
	// resolve itself in single-digit seconds either way. So this bound exists
	// to catch a truly stuck subprocess, not to budget for expected latency —
	// raised from 5s (BUG-077: observed timing out under host CPU contention
	// from an unrelated full-package test run, even though the git command
	// itself wasn't stuck) to a value with more headroom for scheduling
	// delay under load.
	listWorktreesTimeout = 20 * time.Second
	dirCacheMaxSize      = 256
	dirCacheTTL          = 60 * time.Second
)

// outsideMessage is what the worktree list says for a repository it may not look at.
const outsideMessage = "worktrees are listed for repositories under the home directory or in a session; this path is neither"

// PathCompletionService handles RPC methods for filesystem path completion.
// It caches directory listings in a DirCache to avoid repeated os.ReadDir calls.
type PathCompletionService struct {
	cache  *fsops.DirCache
	browse fsops.BrowsePolicy
}

// SetBrowsePolicy widens what may be listed beyond the home directory; call before serving.
func (p *PathCompletionService) SetBrowsePolicy(policy fsops.BrowsePolicy) { p.browse = policy }

// NewPathCompletionService creates a PathCompletionService with a DirCache.
func NewPathCompletionService() *PathCompletionService {
	return &PathCompletionService{
		cache: fsops.NewDirCache(dirCacheMaxSize, dirCacheTTL),
	}
}

// readListedDir reads the directory that was decided on, bounded by pathCompletionTimeout
// to guard against slow or network file systems.
func readListedDir(ctx context.Context, listed fsops.ListedDir) ([]os.DirEntry, error) {
	type dirResult struct {
		entries []os.DirEntry
		err     error
	}
	resultCh := make(chan dirResult, 1)
	listCtx, cancel := context.WithTimeout(ctx, pathCompletionTimeout)
	defer cancel()

	go func() {
		dirFile, err := listed.Open()
		if err != nil {
			resultCh <- dirResult{err: err}
			return
		}
		entries, err := dirFile.ReadDir(-1)
		_ = dirFile.Close()
		resultCh <- dirResult{entries: entries, err: err}
	}()

	select {
	case result := <-resultCh:
		return result.entries, result.err
	case <-listCtx.Done():
		return nil, listCtx.Err()
	}
}

// completionReadFailure maps a failed directory read to the response the client expects.
func completionReadFailure(err error, baseDir string, pathExists bool) (*connect.Response[sessionv1.ListPathCompletionsResponse], error) {
	switch {
	case errors.Is(err, fsops.ErrNotBrowsable):
		return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{BaseDir: baseDir, BaseDirExists: true, PathExists: pathExists}), nil
	case os.IsPermission(err):
		return nil, connect.NewError(connect.CodePermissionDenied, err)
	case os.IsNotExist(err):
		return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{BaseDir: baseDir, BaseDirExists: false, PathExists: pathExists}), nil
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return nil, connect.NewError(connect.CodeDeadlineExceeded, fmt.Errorf("directory listing timed out"))
	default:
		return nil, connect.NewError(connect.CodeInternal, err)
	}
}

// ListPathCompletions returns filesystem entries matching the given path prefix.
func (p *PathCompletionService) ListPathCompletions(
	ctx context.Context,
	req *connect.Request[sessionv1.ListPathCompletionsRequest],
) (*connect.Response[sessionv1.ListPathCompletionsResponse], error) {
	pathPrefix := req.Msg.GetPathPrefix()
	maxResults := int(req.Msg.GetMaxResults())
	directoriesOnly := req.Msg.GetDirectoriesOnly()

	if maxResults <= 0 {
		maxResults = pathCompletionDefaultMax
	}
	if maxResults > pathCompletionHardMax {
		maxResults = pathCompletionHardMax
	}

	// Expand ~ before any path splitting.
	expanded, err := fsops.ExpandTilde(pathPrefix)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}

	// Determine whether the exact expanded path exists as a directory.
	// Intentionally directory-only: clients use this for path completion,
	// where only directories are valid navigation targets.
	pathExists := false
	if info, statErr := os.Stat(expanded); statErr == nil {
		pathExists = info.IsDir()
	}

	// Split into base directory and filter prefix.
	baseDir, filterPrefix := splitPathPrefix(expanded)

	// Check whether the base directory exists.
	baseDirInfo, baseDirStatErr := os.Stat(baseDir)
	baseDirExists := baseDirStatErr == nil && baseDirInfo.IsDir()

	if !baseDirExists {
		return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{
			BaseDir:       baseDir,
			BaseDirExists: false,
			PathExists:    pathExists,
		}), nil
	}

	// Existence flags stay accurate outside the browsable areas, so the omnibar can
	// still start a session there; only the entries are withheld.
	listed, err := p.browse.Listing(baseDir)
	if err != nil {
		return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{
			BaseDir:       baseDir,
			BaseDirExists: true,
			PathExists:    pathExists,
		}), nil
	}
	if !listed.IsDir() {
		return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{
			BaseDir:       baseDir,
			BaseDirExists: false,
			PathExists:    pathExists,
		}), nil
	}
	realDir, show := listed.Dir, listed.Show

	// Capture directory mtime from the already-computed baseDirInfo for cache keying.
	dirMtime := baseDirInfo.ModTime()

	// Check the cache before hitting the filesystem.
	dirEntries, cached := p.cache.Get(realDir)
	if !cached {
		var readErr error
		dirEntries, readErr = readListedDir(ctx, listed)
		if readErr != nil {
			return completionReadFailure(readErr, baseDir, pathExists)
		}
		p.cache.Put(realDir, dirEntries, dirMtime)
	}

	// Filter entries and build the response.
	showHidden := strings.HasPrefix(filterPrefix, ".")
	var protoEntries []*sessionv1.PathEntry
	truncated := false

	for _, entry := range dirEntries {
		name := entry.Name()

		// Skip hidden files unless the filter itself starts with ".".
		if !show(name) || (!showHidden && strings.HasPrefix(name, ".")) {
			continue
		}

		// Skip entries that don't match the filter prefix.
		if filterPrefix != "" && !strings.HasPrefix(name, filterPrefix) {
			continue
		}

		// Determine whether the entry is a directory, following symlinks.
		isDir := entry.IsDir()
		if entry.Type()&os.ModeSymlink != 0 {
			fullPath := filepath.Join(baseDir, name)
			if info, statErr := os.Stat(fullPath); statErr == nil {
				isDir = info.IsDir()
			} else {
				// Broken symlink: skip.
				continue
			}
		}

		if directoriesOnly && !isDir {
			continue
		}

		if len(protoEntries) >= maxResults {
			truncated = true
			break
		}

		protoEntries = append(protoEntries, &sessionv1.PathEntry{
			Path:        filepath.Join(baseDir, name),
			Name:        name,
			IsDirectory: isDir,
		})
	}

	return connect.NewResponse(&sessionv1.ListPathCompletionsResponse{
		Entries:       protoEntries,
		BaseDir:       baseDir,
		Truncated:     truncated,
		BaseDirExists: true,
		PathExists:    pathExists,
	}), nil
}

// ListWorktrees returns the git worktrees for a given repository path.
func (p *PathCompletionService) ListWorktrees(
	ctx context.Context,
	req *connect.Request[sessionv1.ListWorktreesRequest],
) (*connect.Response[sessionv1.ListWorktreesResponse], error) {
	repoPath := req.Msg.GetRepoPath()

	expanded, err := fsops.ExpandTilde(repoPath)
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	expanded = strings.TrimRight(expanded, "/")

	if !filepath.IsAbs(expanded) {
		return connect.NewResponse(&sessionv1.ListWorktreesResponse{}), nil
	}
	// The repository is judged, and then used, by where it really is.
	browsed, err := p.browse.Resolve(expanded)
	if err != nil {
		if errors.Is(err, fsops.ErrNotBrowsable) {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New(outsideMessage))
		}
		return connect.NewResponse(&sessionv1.ListWorktreesResponse{}), nil
	}
	expanded = browsed.Abs()

	// Bound the git subprocess so a hung/slow filesystem can't block the
	// omnibar's "existing worktree" dropdown forever.
	listCtx, cancel := context.WithTimeout(ctx, listWorktreesTimeout)
	defer cancel()

	infos, err := gitprovider.Backend().ListWorktrees(listCtx, backend.Local{Root: backend.RepoRoot(expanded)})
	if err != nil {
		if listCtx.Err() != nil {
			return nil, connect.NewError(connect.CodeDeadlineExceeded, fmt.Errorf("listing worktrees timed out"))
		}
		// Not a git repo or git not available — return empty list gracefully.
		return connect.NewResponse(&sessionv1.ListWorktreesResponse{}), nil
	}

	return connect.NewResponse(&sessionv1.ListWorktreesResponse{Worktrees: worktreeEntries(infos)}), nil
}

// worktreeEntries converts backend worktree infos to proto entries; the first listed
// worktree is the main one.
func worktreeEntries(infos []backend.WorktreeInfo) []*sessionv1.WorktreeEntry {
	result := make([]*sessionv1.WorktreeEntry, 0, len(infos))
	for i, info := range infos {
		result = append(result, &sessionv1.WorktreeEntry{
			Path:   string(info.Path),
			IsMain: i == 0,
			Branch: strings.TrimPrefix(string(info.Branch), "refs/heads/"),
		})
	}
	return result
}

// splitPathPrefix splits an expanded path into a base directory and a filter prefix.
// The base directory is everything up to the last slash; the filter prefix is the
// trailing partial segment to match against directory entries.
//
// Examples:
//
//	"/home/user/proj" → ("/home/user", "proj")
//	"/home/user/"     → ("/home/user", "")
//	"/"               → ("/", "")
//	"proj"            → (".", "proj")
//	""                → (".", "")
func splitPathPrefix(expanded string) (baseDir, filterPrefix string) {
	if expanded == "" {
		return ".", ""
	}
	dir := filepath.Dir(expanded)
	base := filepath.Base(expanded)
	// If expanded ends with a separator, Dir strips it and Base returns the last element.
	// Detect trailing separator to treat as "list this directory".
	if expanded[len(expanded)-1] == filepath.Separator || expanded[len(expanded)-1] == '/' {
		return filepath.Clean(expanded), ""
	}
	return dir, base
}
