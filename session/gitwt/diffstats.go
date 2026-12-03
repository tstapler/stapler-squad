package gitwt

import (
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/session/git"
)

// mainBranch is the base HasCommitsAheadOfMain compares against. It mirrors the backlog-owned
// BounceMainBranch; session/unfinished cannot be imported here (import cycle through pkg/events).
const mainBranch = "main"

// DiffStatsInput is what RefreshDiffStats reads from its owner, copied under the owner's lock.
type DiffStatsInput struct {
	Started bool
	Paused  bool
	// WorkingDir is the repository directory used when the session has no worktree.
	WorkingDir string
}

// DiffStatsOutcome tells the owner what RefreshDiffStats could not do itself. The cached diff
// stats and ahead signal are already stored on the Manager, which guards them with its own lock.
type DiffStatsOutcome struct {
	// NeedsPause is true when the worktree directory is gone; the owner moves the session to
	// Paused under its own lock. The cached stats are already cleared.
	NeedsPause bool
	Err        error
}

// RefreshDiffStats recomputes and stores the diff stats (and, with a worktree, the
// has-commits-ahead signal). It does git I/O and must be called without the owner's lock held.
func (gm *Manager) RefreshDiffStats(in DiffStatsInput) DiffStatsOutcome {
	if !in.Started {
		gm.ClearDiffStats()
		return DiffStatsOutcome{}
	}
	if in.Paused {
		return DiffStatsOutcome{}
	}
	if !gm.HasWorktree() {
		gm.refreshDirDiffStats(in.WorkingDir)
		return DiffStatsOutcome{}
	}

	compute := gm.ComputeDiffIfReady
	if gm.computeDiff != nil {
		compute = gm.computeDiff
	}
	stats, needsPause := compute()
	if needsPause {
		gm.ClearDiffStats()
		return DiffStatsOutcome{NeedsPause: true}
	}
	if stats != nil && stats.Error != nil {
		return DiffStatsOutcome{Err: fmt.Errorf("failed to get diff stats: %w", stats.Error)}
	}

	// HasCommitsAheadOfMain fails open (true on error), so its error is ignored by contract.
	var hasCommits bool
	if wt := gm.GetWorktree(); wt != nil {
		hasCommits, _ = wt.HasCommitsAheadOfMain(mainBranch)
	}
	gm.storeDiffResult(stats, hasCommits)
	return DiffStatsOutcome{}
}

// refreshDirDiffStats stores the committed-range diff for a session without a worktree. It does
// nothing until a base SHA is known.
func (gm *Manager) refreshDirDiffStats(workingDir string) {
	dirBase := gm.GetDirBaseSHA()
	if dirBase == "" {
		return
	}
	gm.SetDiffStats(computeDirDiffStats(workingDir, dirBase))
}

// storeDiffResult replaces the cached stats and ahead signal together so a reader never sees one
// from a newer refresh than the other.
func (gm *Manager) storeDiffResult(stats *git.DiffStats, hasCommitsAhead bool) {
	gm.mu.Lock()
	defer gm.mu.Unlock()
	gm.diffStats = stats
	gm.diffStatsAt = time.Now()
	gm.hasCommitsAhead = hasCommitsAhead
}

// computeDirDiffStats is `git diff baseSHA..HEAD` through go-git, not a subshell, because this
// is a poll-cadence path. It returns nil on any error: the diff is cosmetic.
func computeDirDiffStats(repoPath, baseSHA string) *git.DiffStats {
	headSHA, err := git.GetHeadCommitSHA(repoPath)
	if err != nil {
		return nil
	}
	stats, err := git.DiffContentBetween(repoPath, baseSHA, headSHA)
	if err != nil {
		return nil
	}
	return stats
}
