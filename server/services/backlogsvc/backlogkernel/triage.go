package backlogkernel

import (
	"errors"
	"os"
	"time"

	"github.com/tstapler/stapler-squad/session/backlog/pipeline"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
)

// TriageCallBudget bounds a single headless triage LLM call — now a backstop
// against a call that never stops producing output, since headless.idleTimeout
// (session/headless/pool.go) is the primary, much faster defense against a
// genuinely hung call. Must stay strictly less than
// session.maxHeadlessTriageSessionStaleness (session/backlog_lifecycle_triage.go),
// with margin, so the periodic staleness sweep never races a call that's
// still legitimately running (see BUG-055).
const TriageCallBudget = 3 * time.Hour

// MaxTriageSessionAge is the maximum age of an open triage ItemSession before it is
// treated as orphaned in the re-trigger guard, preventing a hung or leaked session
// from blocking re-trigger indefinitely. Derived from TriageCallBudget (not a bare
// literal) so it can't drift below the real call budget again — mirrors
// maxHeadlessTriageSessionStaleness's identical invariant (session/backlog_lifecycle_triage.go).
const MaxTriageSessionAge = TriageCallBudget + 15*time.Minute

// PlanArtifactsPathMissing reports whether item has a recorded
// PlanArtifactsPath that no longer exists on disk — e.g. the triage worktree
// that produced it was reaped by CleanupTerminalItem after the item went
// terminal and was later reopened. domain.TransitionGuard itself does no I/O
// (session/domain is a pure package by design — see its doc comment), so
// every guardInput-building call site performs this os.Stat and sets
// PlanArtifactsPathMissing, mirroring the existing caller-side
// hasUnresolvedBlockers query above. Only checked for the ->in_progress
// guard, so this is a no-op os.Stat for every other transition and for any
// item without a plan path at all.
func PlanArtifactsPathMissing(item *backlogdto.BacklogItemData, to domain.BacklogStatus) bool {
	if to != domain.BacklogStatusInProgress || item.PlanArtifactsPath == "" {
		return false
	}
	_, statErr := os.Stat(item.PlanArtifactsPath)
	return statErr != nil
}

var ErrReviewInFlight = errors.New("a review for this item is already in flight")

// ResolveACSnapshot returns the acceptance criteria to use for a re-review. It prefers
// the snapshot captured at work-session start; falls back to the item's current AC.
func ResolveACSnapshot(workSession *backlogdto.ItemSessionSummary, itemAC domain.AcCriteriaJSON) []domain.AcCriterion {
	live, _ := domain.ParseAcCriteria(itemAC)
	if workSession != nil && workSession.AcSnapshot != "" {
		if ac, _ := domain.ParseAcCriteria(workSession.AcSnapshot); len(ac) > 0 {
			return pipeline.MergeLiveCriterionNotes(ac, live)
		}
	}
	return live
}
