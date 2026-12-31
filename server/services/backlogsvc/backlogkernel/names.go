package backlogkernel

import (
	"path/filepath"
	"strings"
)

// PrFixMainBranch is the branch AutoReopenForPRFix syncs a PR's branch against before
// respawning a fix session. This repo's convention is "main" (see CLAUDE.md).
//
// Still the literal "main" on purpose: isCodeShippedToMain and syncPRBranchWithMain
// gate transitions and push merges, which a master-default repo would newly activate.
// The read-only ship-status display resolves the real default branch instead.
const PrFixMainBranch = "main"

// Slugify converts s to a lowercase hyphen-delimited slug safe for file paths.
func Slugify(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// BacklogWorkBranchSlug is the single source of truth for the deterministic
// worktree/branch slug a backlog item's work session uses, given its repo path
// and a short title identifying it (the triage-suggested title, or
// triageShortTitle's item.Title-derived fallback). session.CreateBacklogWorktree
// (session/instance_worktree.go) prefixes this with "backlog/" to get the real
// git branch.
//
// This function exists because the formula was previously duplicated —
// spawnSessionAfterGates computed it inline for a real spawn, and
// retitleTriageWorktreeToFinalBranch (below) independently recomputed it ahead
// of time so the triage worktree could be renamed onto the same branch before
// spawn ever runs. The two silently drifted once already (see
// TestBacklogFullLifecycle_SDDTriageWorktreeIsReusedBySpawnedWorkSession,
// which failed against that duplicated version — a fresh worktree was created
// from main instead of reusing triage's). Every caller that needs this slug
// MUST go through this function, not reimplement the formula.
func BacklogWorkBranchSlug(repoPath, title string) string {
	repoName := Slugify(filepath.Base(repoPath))
	return Slugify(repoName + "-" + title)
}

// SanitizeTriageTitle turns an LLM-supplied HeadlessTriageResult.Title into a
// value safe to use as a filepath.Join path segment, a commit message
// fragment, and branch-name input. ParseHeadlessTriageResult
// (session/backlog_triage.go) unmarshals Title straight from the triage LLM's
// JSON output and never sanitizes it — used raw, a crafted title such as
// "../../../etc/passwd" resolves outside triageWorkDir when joined into
// PlanArtifactsPath, which readPlanFile (session/backlog_review.go) later
// opens: an arbitrary-file-read primitive if a backlog item's content can
// steer the triage LLM's output (this repo already treats triage-time prompt
// injection as a realistic threat, not hypothetical). Slugify already strips
// everything but lowercase alnum/hyphen, which rules out ".." and any path
// separator, so it doubles as the sanitizer here; callers must use this
// return value (not result.Title) everywhere the title reaches a path,
// commit message, or branch name. Falls back to a short itemID-derived slug
// when the title sanitizes away to nothing (empty, or all punctuation/symbols).
func SanitizeTriageTitle(title, itemID string) string {
	if s := Slugify(title); s != "" {
		return s
	}
	return "item-" + itemID[:min(len(itemID), 8)]
}
