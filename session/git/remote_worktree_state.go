package git

// remote_worktree_state.go: the questions a restored remote worktree must answer on the remote
// host. The local paths (os.Stat, go-git on a local path) would answer about this machine, where
// the remote worktree does not exist, and so read "gone" or "clean" for a worktree that is neither.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/tstapler/stapler-squad/session/git/backend"
)

const remoteWorktreeOpTimeout = 30 * time.Second

// IsRemote reports whether this worktree lives on a remote host.
func (g *GitWorktree) IsRemote() bool { return g.commandRunner().IsRemote() }

// exitStatusOf extracts a process exit status from local (ExitCode) and SSH (ExitStatus) errors.
func exitStatusOf(err error) (int, bool) {
	var ec interface{ ExitCode() int }
	if errors.As(err, &ec) {
		return ec.ExitCode(), true
	}
	var es interface{ ExitStatus() int }
	if errors.As(err, &es) {
		return es.ExitStatus(), true
	}
	return 0, false
}

// DirExists reports whether the worktree directory exists, on the remote host for a remote
// worktree. A transport failure is an error, not "missing": an unreachable host must not read as
// a deleted worktree.
func (g *GitWorktree) DirExists() (bool, error) {
	if !g.IsRemote() {
		_, err := os.Stat(g.worktreePath)
		if err == nil {
			return true, nil
		}
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	if _, err := g.commandRunner().Run(ctx, "", "test", "-d", g.worktreePath); err != nil {
		// Any exit status means "missing" only because the transport reports real exit statuses:
		// a lossy wrapper that collapses failures to one status would read as a deleted worktree.
		if _, isExit := exitStatusOf(err); isExit {
			return false, nil
		}
		return false, fmt.Errorf("check remote worktree %s: %w", g.worktreePath, err)
	}
	return true, nil
}

// remoteIsDirty is `git status` on the remote worktree. The intent is destructive: the answer gates removal.
func (g *GitWorktree) remoteIsDirty(path string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	return g.gitBackend().IsDirty(ctx, g.locate(path), backend.IntentDestructive)
}

// remoteDiff is the committed-plus-uncommitted diff of the remote worktree against its base
// commit, plus the untracked files (bounded: see addRemoteUntracked).
func (g *GitWorktree) remoteDiff() *DiffStats {
	stats := &DiffStats{}
	exists, err := g.DirExists()
	if err != nil {
		stats.Error = err
		return stats
	}
	if !exists {
		stats.Error = fmt.Errorf("worktree path does not exist: %s", g.worktreePath)
		return stats
	}
	base := g.GetBaseCommitSHA()
	if base == "" || base == "unknown" {
		return stats
	}
	ctx, cancel := context.WithTimeout(context.Background(), remoteWorktreeOpTimeout)
	defer cancel()
	loc := g.locate(g.worktreePath)
	spec := backend.DiffSpec{Base: backend.RefName(base), Intent: backend.IntentDisplay}
	rows, err := g.gitBackend().DiffNumstat(ctx, loc, spec)
	if err != nil {
		stats.Error = fmt.Errorf("remote diff stats: %w", err)
		return stats
	}
	for _, row := range rows {
		stats.Added += row.Added
		stats.Removed += row.Deleted
	}
	content, err := g.gitBackend().Diff(ctx, loc, spec)
	if err != nil {
		stats.Error = fmt.Errorf("remote diff: %w", err)
		return stats
	}
	stats.Content = strings.ToValidUTF8(content, "�")
	if err := g.addRemoteUntracked(ctx, loc, stats); err != nil {
		stats.Error = fmt.Errorf("remote untracked files: %w", err)
	}
	return stats
}

const (
	// remoteUntrackedMaxFiles and remoteUntrackedMaxBytes bound the work one poll does over SSH:
	// each file is one round trip. A file past the size cap, and a binary one, is left out of the
	// counts like git's "-" rows; files past the count cap are not read.
	remoteUntrackedMaxFiles = 50
	remoteUntrackedMaxBytes = 256 << 10
)

// addRemoteUntracked adds the untracked, non-ignored files to stats the way the local diff does:
// each text file counts as all-added lines and appears as a new-file patch. Nothing is staged.
func (g *GitWorktree) addRemoteUntracked(ctx context.Context, loc backend.RepoLocation, stats *DiffStats) error {
	untracked, err := g.gitBackend().ListUntracked(ctx, loc)
	if err != nil {
		return err
	}
	var patches strings.Builder
	for i, rel := range untracked {
		if i >= remoteUntrackedMaxFiles {
			break
		}
		data, err := g.commandRunner().Run(ctx, "", "head", "-c", strconv.Itoa(remoteUntrackedMaxBytes+1), "--", path.Join(g.worktreePath, string(rel)))
		if err != nil || len(data) > remoteUntrackedMaxBytes || bytes.IndexByte(data, 0) >= 0 {
			continue
		}
		added, patch := newFilePatch(string(rel), strings.ToValidUTF8(string(data), "�"))
		stats.Added += added
		patches.WriteString(patch)
	}
	if patches.Len() > 0 {
		stats.Content += patches.String()
	}
	// A deadline that cut the reads short must not pass as a complete (smaller) diff.
	return ctx.Err()
}

// newFilePatch renders text as the patch git shows for a new file and returns its line count.
func newFilePatch(rel, text string) (int, string) {
	var b strings.Builder
	fmt.Fprintf(&b, "diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", rel, rel, rel)
	if text == "" {
		return 0, b.String()
	}
	noNewline := !strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	fmt.Fprintf(&b, "@@ -0,0 +1,%d @@\n", len(lines))
	for _, l := range lines {
		b.WriteString("+" + l + "\n")
	}
	if noNewline {
		b.WriteString("\\ No newline at end of file\n")
	}
	return len(lines), b.String()
}
