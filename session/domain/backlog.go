// Package domain contains pure domain types for the backlog subsystem.
// It imports only standard library packages — no ent, no headless, no git deps —
// so it can be imported by any layer (server, adapters, pkg/events) without
// creating an import cycle with the parent session package.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// TransitionDenial is the structured payload of a StuckReasonTransitionDenied
// row, persisted in the row's context string so no schema change is needed.
type TransitionDenial struct {
	Caller, From, To, Reason string
}

const transitionDeniedPrefix = "transition denied: "

// DequeueSpawnFailedContextPrefix starts the context of a spawn_failed row opened by
// DequeueNextQueuedItems' spawn backoff (item rolled back to ready/queued). It tells that
// use apart from the review-reopen one (item stranded in_progress after a failed rollback).
const DequeueSpawnFailedContextPrefix = "dequeue spawn failed: "

// IsDequeueSpawnFailedContext reports whether a spawn_failed row came from the dequeue backoff.
func IsDequeueSpawnFailedContext(ctx string) bool {
	return strings.HasPrefix(ctx, DequeueSpawnFailedContextPrefix)
}

// FormatTransitionDeniedContext renders d plus free-text detail as
// "transition denied: caller=.. from=.. to=.. denied_reason=..; <detail>".
func FormatTransitionDeniedContext(d TransitionDenial, detail string) string {
	return fmt.Sprintf("%scaller=%s from=%s to=%s denied_reason=%s; %s", transitionDeniedPrefix, d.Caller, d.From, d.To, d.Reason, detail)
}

// ParseTransitionDeniedContext inverts FormatTransitionDeniedContext; ok is
// false for any context it did not produce.
func ParseTransitionDeniedContext(ctx string) (d TransitionDenial, ok bool) {
	rest, found := strings.CutPrefix(ctx, transitionDeniedPrefix)
	if !found {
		return d, false
	}
	head, _, _ := strings.Cut(rest, ";")
	for _, kv := range strings.Fields(head) {
		k, v, _ := strings.Cut(kv, "=")
		switch k {
		case "caller":
			d.Caller = v
		case "from":
			d.From = v
		case "to":
			d.To = v
		case "denied_reason":
			d.Reason = v
		}
	}
	return d, d.Caller != "" && d.From != "" && d.To != "" && d.Reason != ""
}

// BacklogStatus represents the lifecycle state of a backlog item. The type
// is open, not a closed enum: the 9 constants below are its built-in subset,
// but an operator-configured custom workflow stage (Epic 2.3's
// ConfiguredWorkflowEngine) is also a valid BacklogStatus value — no
// distinct "custom stage slug" type exists, and none is planned. See the
// "BacklogStatus becomes the open stage-slug type" decision
// (project_plans/backlog-custom-workflow-stages/implementation/plan.md,
// Epic 2.1) for the full rationale.
type BacklogStatus string

const (
	BacklogStatusIdea       BacklogStatus = "idea"
	BacklogStatusRefining   BacklogStatus = "refining"
	BacklogStatusReady      BacklogStatus = "ready"
	BacklogStatusQueued     BacklogStatus = "queued"
	BacklogStatusInProgress BacklogStatus = "in_progress"
	BacklogStatusReview     BacklogStatus = "review"
	BacklogStatusPRPending  BacklogStatus = "pr_pending"
	BacklogStatusDone       BacklogStatus = "done"
	BacklogStatusArchived   BacklogStatus = "archived"
)

// DefaultBacklogPriority is the default priority assigned to new backlog items
// when no priority is specified. Lower values indicate higher priority.
const DefaultBacklogPriority = 3

// StuckReason is a validated string-backed enum of the classes a backlog item
// can be "stuck" for — matching the house BacklogStatus/ReviewOutcome style
// (validated at the boundary via IsValid, not a truly-unrepresentable sum
// type). Only these compile-time constants should ever reach MarkStuck; no
// unvalidated string should reach the DB.
type StuckReason string

const (
	// StuckReasonPRReadyUnmerged: a pr_pending item's PR is green, mergeable,
	// and unmerged past the threshold (see prReadyToMergeSolo).
	StuckReasonPRReadyUnmerged StuckReason = "pr_ready_unmerged"
	// StuckReasonReworkCap: the auto-rework loop hit maxAutoReworkIterations
	// and parked the item for manual action.
	StuckReasonReworkCap StuckReason = "rework_cap"
	// StuckReasonOversizedScope: TriggerTriage found the item's estimated scope over
	// the configured diff budget, split it into sibling items and parked the original.
	// The row doubles as the idempotency record that stops a re-split.
	StuckReasonOversizedScope StuckReason = "oversized_scope"
	// StuckReasonAbandonedReview: a review-status item has a review verdict on
	// record but nothing active in flight.
	StuckReasonAbandonedReview StuckReason = "abandoned_review"
	// StuckReasonStaleWork: an in_progress item's active work session reported
	// no progress for longer than maxWorkSessionStaleness.
	StuckReasonStaleWork StuckReason = "stale_work"
	// StuckReasonBouncing: an item crossed in_progress <-> review >= bounceThreshold
	// times within bounceLookback with no PASS verdict.
	StuckReasonBouncing StuckReason = "bouncing"
	// StuckReasonPushFailed: pushAndCreatePR failed (push rejected / gh pr
	// create errored) leaving a post-review item with no pr_number.
	StuckReasonPushFailed StuckReason = "push_failed"
	// StuckReasonOrphanedTriage: an idea-status item's triage session ended
	// without ever transitioning the item to ready. Covers two shapes: the
	// session is still open and has gone stale (crashed, was killed, or the
	// server restarted mid-triage), or the session already ended cleanly (the
	// headless call errored, or returned output the triage parser rejected —
	// e.g. a premature "still working" status message instead of the final
	// JSON block, confirmed live 2026-07-29/30, see
	// docs/tasks/backlog-feature-improvement.md's 2026-07-30 entry) but
	// TriggerTriage never reached its idea->ready transition. Previously only
	// the first shape was detected, and only when a human manually
	// re-triggered triage (tombstoneOrphanTriageSessions); this reason lets the
	// periodic stuck sweep catch both shapes without a manual retry — see
	// reconcileOrphanedTriageItems (session/backlog_lifecycle.go).
	StuckReasonOrphanedTriage StuckReason = "orphaned_triage"
	// StuckReasonAutonomousStuck: an autonomous driver run stopped after
	// maxTurns without a DONE signal. Previously only surfaced as a one-off
	// ephemeral notification (onAutonomousDriverComplete), invisible to the
	// Unfinished tab's durable stuck-reason system.
	StuckReasonAutonomousStuck StuckReason = "autonomous_stuck"
	// StuckReasonSpawnFailed: SpawnSessionFromItem failed after an item was moved to
	// in_progress. Callers: AutoReopenAfterFailedReview (rollback -> review),
	// AutoReopenForPRFix (rollback -> pr_pending), DequeueNextQueuedItems (rollback ->
	// fromStatus). In the first two, and in Dequeue when its rollback also fails, the row
	// marks an item stranded at in_progress with no session; after a successful Dequeue
	// rollback it instead carries the retry backoff.
	StuckReasonSpawnFailed StuckReason = "spawn_failed"
	// StuckReasonPlanNotApproved: DequeueNextQueuedItems' planning gate
	// (SkipPlanning=false, PlanApproved=false) refuses to claim a queued item
	// indefinitely — by design (see that function's doc comment) — with only a
	// per-tick WARNING log and no durable, human-visible signal. Confirmed live
	// 2026-07-22: three items sat queued for days, silently re-blocked on every
	// 60s tick, invisible on the kanban board (BUG-037) and with no "Approve
	// Plan" action anywhere in the UI to unblock them.
	StuckReasonPlanNotApproved StuckReason = "plan_not_approved"
	// StuckReasonPRPendingNoPR: an item is in pr_pending status but has no PR
	// reference (pr_number == 0, pr_url == ""). Every downstream reconciler
	// (ReconcilePRPending's FindPRPendingItems query, EnablePRAutoMerge, etc.)
	// requires a real PrNumber, so an item in this shape is invisible to
	// everything else and sits in pr_pending permanently with nothing left to
	// poll or retry (BUG-040). Detection-only backstop: two write-ordering
	// bugs (pushAndCreatePR's best-effort field persist; ReconcilePRPending's
	// closed-PR branch clearing fields before confirming the reopen actually
	// succeeded) were found and fixed as the direct cause of the live incident
	// this reason was added for, but this detector exists so any *future*
	// mistake with the same shape — "a write silently doesn't happen or
	// happens out of order, and nothing detects the resulting dead end" — is
	// still visible and retryable from /unfinished rather than a silent
	// permanent stall.
	StuckReasonPRPendingNoPR StuckReason = "pr_pending_no_pr"
	// StuckReasonReworkBlockedStale: a review-status item's failed-review
	// rework attempt is blocked because its prior work session is still alive
	// (hasActiveWorkSession's guard, in AutoReopenAfterFailedReview) but has
	// produced no output for longer than maxReworkBlockStaleness (15min — see
	// project_plans/review-gate-stale-session-rework/decisions/ADR-001-
	// staleness-threshold-recalibration.md). Set by
	// notifyIfActiveWorkSessionStale (server/services/backlog_service_triage.go),
	// resolved by ResolveReworkBlockedStaleIfRecovered once the session
	// produces output again, leaves review, or its work session ends.
	// Distinct from StuckReasonStaleWork, which covers the structurally
	// similar but different-status case of an in_progress item's active work
	// session going stale — the two are deliberately kept as separate reasons
	// (different item status, different threshold, different urgency) rather
	// than merged.
	StuckReasonReworkBlockedStale StuckReason = "rework_blocked_stale"
	// StuckReasonPRNeedsFix: a pr_pending item's PR has failing CI, blocking
	// reviews, or a merge conflict (ReconcilePRPending's spawn-fix branches).
	// Gates ReconcilePRPending's AutoReopenForPRFix dispatch through the
	// shared remediation backoff (Storage.RemediationDue) so a PR that keeps
	// failing CI doesn't get a fresh fix session spawned on every ~60s
	// reconciliation tick indefinitely — previously ungated, unlike every
	// sibling remediation call site in session/backlog_lifecycle.go (see
	// docs/tasks/backlog-feature-improvement.md's 2026-07-28 entry). Resolved
	// once the PR becomes healthy again or the item reaches done.
	StuckReasonPRNeedsFix StuckReason = "pr_needs_fix"
	// StuckReasonRespawnBlockedActive: an automated respawn attempt
	// (AutoRespawnAutonomousWork, AutoReopenForPRFix, or AutoRespawnReview —
	// server/services/backlog_service_triage.go) was skipped because the item
	// already has an active work or review session, per
	// findActiveWorkSession/findActiveReviewSession. Before this reason
	// existed, all three call sites only log.InfoLog().Printf'd the skip —
	// zero operator-visible signal and no audit record, strictly worse than
	// spawnSessionAfterGates' own 8b guard (activeWorkSessionBlockedError),
	// which at least returns a progress-enriched error to its synchronous
	// caller (docs/tasks/backlog-feature-improvement.md, 2026-07-31/
	// 2026-08-03 updates). Set by notifyRespawnBlockedByActiveSession, which
	// reuses workSessionStaleness for the same "still active" vs. "likely
	// stalled" distinction. Distinct from StuckReasonReworkBlockedStale
	// (review-status-only, staleness-gated) since this fires regardless of
	// staleness and covers three different item statuses (in_progress,
	// pr_pending, review). Resolved the next time the guarding function runs
	// past its active-session check (the block has cleared).
	StuckReasonRespawnBlockedActive StuckReason = "respawn_blocked_active"
	// StuckReasonLikelyFlaky: session.IsFlakyVerdictFlipFlop or
	// session.IsTestOnlyReworkCycle matched on this item's recent review
	// history — behavioral evidence (not a keyword match on title/description;
	// see project_plans/backlog-bounce-escalation/decisions/ADR-002) that the
	// review outcome may be non-deterministic rather than a real pass/fail
	// signal. Purely informational: set alongside AutoReopenAfterFailedReview's
	// existing reopen/park decision, never gating it — a misfiring heuristic
	// here cannot newly stall an item that would otherwise proceed. Both
	// predicates carry documented false-positive sources (see their doc
	// comments in session/backlog/stuck/decisions.go); the UI should present this as a
	// hint to verify, not a confident verdict.
	StuckReasonLikelyFlaky StuckReason = "likely_flaky"
	// StuckReasonBlockedByDependency: DequeueNextQueuedItems' dependency gate
	// (UnresolvedBlockerItemIDs) skipped this item because at least one of its
	// blocker items (session/ent/schema/backlog_item_dependency.go) has not yet
	// reached a resolved status (done or archived — see
	// project_plans/backlog-item-dependencies/decisions/ADR-001-dangling-
	// blocker-resolution.md). Purely detection/visibility: mirrors
	// StuckReasonPlanNotApproved's precedent of surfacing an indefinite,
	// by-design dequeue skip so it's visible on /unfinished and in the item
	// detail view (BlockerChip) instead of only a per-tick log line. Resolved
	// the next time UnresolvedBlockerItemIDs finds no unresolved blocker left
	// for this item.
	StuckReasonBlockedByDependency StuckReason = "blocked_by_dependency"
	// StuckReasonMultipleReasons: a synthetic, aggregate reason marking an
	// item that has multiReasonThreshold or more *other*, non-escalation
	// stuck reasons open simultaneously (session/backlog/stuck/decisions.go's
	// isMultiReasonEscalated). Set/resolved by reconcileMultiReasonEscalation
	// (session/backlog_lifecycle_stuck.go) as the count of open non-escalation
	// reasons crosses the threshold in either direction. Deliberately excludes
	// itself and StuckReasonBounceCapExhausted from its own count (ADR-001)
	// to avoid a self-reinforcing escalation loop. Unlike every other
	// StuckReason, this one carries no independent remediation action of its
	// own — it exists purely as an operator-visible severity signal that an
	// item is stuck for multiple simultaneous reasons, not a single narrow
	// one.
	StuckReasonMultipleReasons StuckReason = "multiple_reasons"
	// StuckReasonBounceCapExhausted: a synthetic, aggregate reason marking an
	// item whose bouncing remediation gate hit MaxRemediationAttempts while
	// StuckReasonBouncing itself is still open (autoReopenWithBackoffGate,
	// session/backlog_lifecycle.go). Signals that automated remediation has
	// given up retrying and the item now needs human intervention. Resolved
	// by reconcileBouncingItems once StuckReasonBouncing itself resolves, or
	// by the selfHealStuck backstop once the item's status leaves
	// in_progress/review entirely. Like StuckReasonMultipleReasons, this is a
	// meta/aggregate signal with no independent remediation action of its
	// own.
	StuckReasonBounceCapExhausted StuckReason = "bounce_cap_exhausted"
	// StuckReasonSteerFailed: AutoReopenForPRFix attempted to steer an
	// already-active session with a PR-fix problem description
	// (SessionSteerer.SteerSessionGuarded) and the delivery itself failed —
	// distinct from StuckReasonRespawnBlockedActive, which covers the
	// degrade paths where a steer was never attempted at all (nil-safe
	// SessionSteerer, session not live, or dedup/debounce suppression). See
	// ADR-002 (project_plans/pr-fix-steering/decisions/): reusing
	// RespawnBlockedActive here would render BlockerChip's fixed "Auto-
	// respawn skipped" label for a strictly worse outcome (attempted and
	// failed). Set/resolved by notifyActiveSessionSteered
	// (server/services/backlogsvc/steer/pr_fix_steer.go); the two reasons are
	// mutually exclusive per item — each path resolves the other.
	StuckReasonSteerFailed StuckReason = "steer_failed"
	// StuckReasonGateTimeout: a custom-transition gate check (any GateKind, not
	// only GateKindCustom) exceeded its bound LivenessDefinition's
	// StalenessThreshold — e.g. a GateKindCustom invocation (Epic 2.4.4's
	// InvokeCustomGateCheck) still open past ExpectedDuration+StalenessMargin.
	// Deliberately one generic reason for every custom-transition/custom-gate
	// liveness timeout, not a value per gate kind or per individual gate — see
	// project_plans/backlog-custom-workflow-stages/implementation/plan.md's
	// "Decision: StuckReasonGateTimeout" (Epic 2.4), which keeps StuckReason a
	// closed, exhaustively-switchable enum. Set by reconcileCustomGateChecks
	// (session/backlog_lifecycle_gates.go), mirroring
	// reconcileOrphanedTriageItems' LivenessEngine-consulting sweep pattern.
	StuckReasonGateTimeout StuckReason = "gate_timeout"
	// StuckReasonBlockedByClaim: DequeueNextQueuedItems skipped this item because
	// a different host holds the cross-host claim for its ExternalURL
	// (project_plans/cross-host-claim-dedup). Claims never expire, so a stale
	// claim would otherwise starve the item silently; this makes the skip
	// visible with an operator override (OverrideClaimBlock).
	StuckReasonBlockedByClaim StuckReason = "blocked_by_claim"
	// StuckReasonWorktreeInconsistent: the worktree consistency sweep flagged an
	// inconsistency it declined to auto-repair. Dual-written alongside its
	// notification when the session has a live linked BacklogItem.
	StuckReasonWorktreeInconsistent StuckReason = "worktree_inconsistent"
	// StuckReasonRepeatedNoopDispatch: an item with a PASS verdict, sitting in
	// review/in_progress, has had N consecutive work sessions end with no new
	// commits (session/backlog/stuck/decisions.go's isRepeatedNoopDispatch). Set by
	// reconcileRepeatedNoopDispatch; while open, the dispatcher
	// (BacklogService.spawnSessionAfterGates) refuses to spawn another work
	// session so the loop cannot continue unattended. Resolved when the item
	// leaves review/in_progress, a new commit lands, or the duplicate claim
	// that usually explains it is confirmed/archived.
	StuckReasonRepeatedNoopDispatch StuckReason = "repeated_noop_dispatch"
	// StuckReasonMergedPRUnverified: a pr_pending item's PR is merged on GitHub,
	// but ReconcilePRPending's ownership guard (session.prOwnership) found no
	// recorded branch or tip commit matching the PR, so it refused the
	// auto-done transition. Fails closed by design; this row exists so that
	// refusal is visible and operator-resolvable (mark done) rather than a
	// per-tick log line on an item that sits in pr_pending forever.
	StuckReasonMergedPRUnverified StuckReason = "merged_pr_unverified"
	// StuckReasonVerdictUndelivered: steerWorkSessionWithVerdict
	// (server/services/backlogsvc/steer/verdict_steer.go) attempted to deliver a
	// recorded review verdict to the item's live work session as a steer and
	// could not — the work session never went idle within
	// defaultVerdictSteerReadyTimeout, is a hidden/background session (read-only
	// steer target), or the steer delivery itself errored. Before this reason
	// existed, notifyVerdictSteerFailed only fired a one-shot WARNING
	// notification with no durable record (confirmed live 2026-10-17: items
	// 4666bc80, 1cfae441, and 6c24cbab all hit this path and aged out of
	// NotificationHistoryStore's 7-day/500-row cap). Detection/visibility only,
	// deliberately with no dedicated automated retry — mirrors
	// StuckReasonSteerFailed's precedent for the structurally identical
	// PR-fix-steer failure: force-writing to a busy/dead PTY is unsafe by the
	// same invariant IsReadyForSteer/SteerSessionGuarded enforce everywhere
	// else, and the work session always has a second delivery path (its own
	// wait_for_backlog_event/ScheduleWakeup polling — the steer is an
	// optimization on top of that, not the only way the verdict reaches it;
	// see that file's header comment). Set by notifyVerdictSteerFailed,
	// resolved by resolveVerdictUndeliveredLogged once a later steer succeeds,
	// and anchored at BacklogStatusReview in selfHealStuck
	// (session/backlog_lifecycle.go) as a backstop once the item leaves review
	// for any other reason.
	StuckReasonVerdictUndelivered StuckReason = "verdict_undelivered"
	// StuckReasonTransitionDenied: an automated caller (today the dequeue
	// claim) was denied by the workflow engine (graph or operator gate), which
	// would otherwise only Warn on every sweep. The row's context carries
	// structured caller/from/to/denied_reason (FormatTransitionDeniedContext);
	// the same caller clears it on its next successful claim.
	StuckReasonTransitionDenied StuckReason = "transition_denied"
	// StuckReasonBlockedByEpicCap: an epic child is held because its epic already has
	// epic_concurrency_cap children in progress. Cleared when the child is dispatched.
	StuckReasonBlockedByEpicCap StuckReason = "blocked_by_epic_cap"
	// StuckReasonBlockedByFileOverlap: an epic child is held because its file_boundaries overlap
	// an in-flight sibling's. Cleared when the child is dispatched.
	StuckReasonBlockedByFileOverlap StuckReason = "blocked_by_file_overlap"
	// StuckReasonBlockedByEpicEscalation: an epic child is held because its epic has an open
	// escalation GuidanceRequest; dispatch resumes once the owner answers.
	StuckReasonBlockedByEpicEscalation StuckReason = "blocked_by_epic_escalation"
	// StuckReasonPRLandedHeld: a pr_pending item's commit is already on the
	// default branch, but its PR targets another branch or could not be looked
	// up. A fix session would merge the default branch into the PR, so this
	// reason deliberately has no retry or reset action.
	StuckReasonPRLandedHeld StuckReason = "pr_landed_held"
	// StuckReasonRepeatedLoop: the autonomous driver saw the session repeat the
	// same tool call, the same error, or an A/B ping-pong past the configured
	// thresholds (session/driver/loop_detector.go), steered it once with a
	// changed-approach prompt, and it tripped again. The driver stops itself
	// (StopReasonLoopDetected) and the orchestration service writes this row.
	StuckReasonRepeatedLoop StuckReason = "repeated_action_loop"
)

// AllStuckReasons lists every valid StuckReason constant.
var AllStuckReasons = []StuckReason{
	StuckReasonPRReadyUnmerged,
	StuckReasonReworkCap,
	StuckReasonAbandonedReview,
	StuckReasonStaleWork,
	StuckReasonBouncing,
	StuckReasonPushFailed,
	StuckReasonOrphanedTriage,
	StuckReasonAutonomousStuck,
	StuckReasonSpawnFailed,
	StuckReasonPlanNotApproved,
	StuckReasonPRPendingNoPR,
	StuckReasonReworkBlockedStale,
	StuckReasonPRNeedsFix,
	StuckReasonRespawnBlockedActive,
	StuckReasonLikelyFlaky,
	StuckReasonBlockedByDependency,
	StuckReasonMultipleReasons,
	StuckReasonBounceCapExhausted,
	StuckReasonSteerFailed,
	StuckReasonGateTimeout,
	StuckReasonBlockedByClaim,
	StuckReasonWorktreeInconsistent,
	StuckReasonRepeatedNoopDispatch,
	StuckReasonMergedPRUnverified,
	StuckReasonVerdictUndelivered,
	StuckReasonTransitionDenied,
	StuckReasonOversizedScope,
	StuckReasonBlockedByEpicCap,
	StuckReasonBlockedByFileOverlap,
	StuckReasonBlockedByEpicEscalation,
	StuckReasonPRLandedHeld,
	StuckReasonRepeatedLoop,
}

// IsValid reports whether r is a known stuck reason value.
func (r StuckReason) IsValid() bool {
	switch r {
	case StuckReasonPRReadyUnmerged, StuckReasonReworkCap, StuckReasonAbandonedReview,
		StuckReasonStaleWork, StuckReasonBouncing, StuckReasonPushFailed, StuckReasonOrphanedTriage,
		StuckReasonAutonomousStuck, StuckReasonSpawnFailed, StuckReasonPlanNotApproved,
		StuckReasonPRPendingNoPR, StuckReasonReworkBlockedStale, StuckReasonPRNeedsFix,
		StuckReasonRespawnBlockedActive, StuckReasonLikelyFlaky, StuckReasonBlockedByDependency,
		StuckReasonMultipleReasons, StuckReasonBounceCapExhausted, StuckReasonSteerFailed,
		StuckReasonGateTimeout, StuckReasonBlockedByClaim, StuckReasonWorktreeInconsistent, StuckReasonRepeatedNoopDispatch,
		StuckReasonMergedPRUnverified, StuckReasonVerdictUndelivered, StuckReasonTransitionDenied,
		StuckReasonOversizedScope, StuckReasonPRLandedHeld,
		StuckReasonBlockedByEpicCap, StuckReasonBlockedByFileOverlap, StuckReasonBlockedByEpicEscalation,
		StuckReasonRepeatedLoop:
		return true
	}
	return false
}

// RequestScope is a validated string-backed enum identifying what a
// GuidanceRequest is attached to — matching the house StuckReason/
// BacklogStatus style. Determines the ownership check and delivery branch
// (see GuidanceRequestDeliveryService).
type RequestScope string

const (
	// RequestScopeBacklogItem: attached to a BacklogItem via item_id.
	RequestScopeBacklogItem RequestScope = "backlog-item"
	// RequestScopeSession: attached to a live/paused session via session_uuid.
	RequestScopeSession RequestScope = "session"
	// RequestScopeStandalone: not attached to anything; human-only surface.
	RequestScopeStandalone RequestScope = "standalone"
)

// IsValid reports whether s is a known request scope value.
func (s RequestScope) IsValid() bool {
	switch s {
	case RequestScopeBacklogItem, RequestScopeSession, RequestScopeStandalone:
		return true
	}
	return false
}

// QuestionType is a validated string-backed enum identifying a
// GuidanceRequest's answer shape, driving which control the React component
// renders.
type QuestionType string

const (
	QuestionTypeYesNo          QuestionType = "yes-no"
	QuestionTypeMultipleChoice QuestionType = "multiple-choice"
	QuestionTypeShortAnswer    QuestionType = "short-answer"
)

// IsValid reports whether t is a known question type value.
func (t QuestionType) IsValid() bool {
	switch t {
	case QuestionTypeYesNo, QuestionTypeMultipleChoice, QuestionTypeShortAnswer:
		return true
	}
	return false
}

// OwnerActionQuestionPrefix marks a GuidanceRequest raised by request_owner_action; the UI
// keys its "waiting for your decision" treatment off it.
const OwnerActionQuestionPrefix = "[Owner action] "

// OwnerActionWaiveResponse is the allowed response that, when the owner picks it on a
// request_owner_action raised with waive_criterion_index, waives that criterion.
const OwnerActionWaiveResponse = "Waive criterion"

var (
	ownerActionWaiverMarker = regexp.MustCompile(`^\[waive criterion (\d+(?:, \d+)*)\] `)
	// Rows raised before the marker became 1-based hold one 0-based index.
	legacyOwnerActionWaiverMarker = regexp.MustCompile(`^\[waive AC (\d+)\] `)
)

// FormatOwnerActionWaiver is the marker a waiver-bearing owner-action question carries
// after OwnerActionQuestionPrefix, so the target criteria survive in the existing row
// and are visible to the owner. It takes 0-based indices and shows 1-based numbers.
func FormatOwnerActionWaiver(criterionIndices ...int) string {
	names := make([]string, len(criterionIndices))
	for i, n := range criterionIndices {
		names[i] = strconv.Itoa(CriterionNumber(n))
	}
	return fmt.Sprintf("[waive criterion %s] ", strings.Join(names, ", "))
}

// ParseOwnerActionWaiver returns the 0-based criteria an owner-action question asks to
// waive, or ok=false when questionText is not a waiver-bearing owner-action question.
func ParseOwnerActionWaiver(questionText string) (criterionIndices []int, ok bool) {
	rest, found := strings.CutPrefix(questionText, OwnerActionQuestionPrefix)
	if !found {
		return nil, false
	}
	m, offset := ownerActionWaiverMarker.FindStringSubmatch(rest), CriterionNumber(0)
	if m == nil {
		m, offset = legacyOwnerActionWaiverMarker.FindStringSubmatch(rest), 0
	}
	if m == nil {
		return nil, false
	}
	for _, field := range strings.Split(m[1], ", ") {
		n, err := strconv.Atoi(field)
		if err != nil || n < offset {
			return nil, false
		}
		criterionIndices = append(criterionIndices, n-offset)
	}
	return criterionIndices, true
}

// AcStatus represents the status of a single acceptance criterion.
type AcStatus string

const (
	AcStatusPending    AcStatus = "pending"
	AcStatusInProgress AcStatus = "in_progress"
	AcStatusDone       AcStatus = "done"
	AcStatusFail       AcStatus = "fail"
	// AcStatusWaived is set only through WaiveAcCriterion (audited), never by an agent's
	// report_progress or a whole-list rewrite. It satisfies the completion gates like AcStatusDone.
	AcStatusWaived AcStatus = "waived"
)

// IsValid reports whether s is a known AC status value.
func (s AcStatus) IsValid() bool {
	switch s {
	case AcStatusPending, AcStatusInProgress, AcStatusDone, AcStatusFail, AcStatusWaived:
		return true
	}
	return false
}

// IsSatisfied reports whether the criterion no longer blocks completion: done or waived.
func (s AcStatus) IsSatisfied() bool { return s == AcStatusDone || s == AcStatusWaived }

// BacklogCategory is a validated string-backed enum classifying a backlog
// item into a coarse bucket (bugfix/feature/chore/refactor). It is purely a
// frontend-defaulting hint — BacklogItemForm.tsx applies each category's
// automation-toggle defaults once, at creation time, into local form state;
// the server only persists and validates the string itself (see
// session.IsValidBacklogCategory), it does not resolve or apply any
// defaults. Unlike StuckReason above, the empty string is a valid value here
// too, meaning "uncategorized" — today's behavior for every existing item,
// preserved exactly.
type BacklogCategory string

const (
	BacklogCategoryBugfix   BacklogCategory = "bugfix"
	BacklogCategoryFeature  BacklogCategory = "feature"
	BacklogCategoryChore    BacklogCategory = "chore"
	BacklogCategoryRefactor BacklogCategory = "refactor"
)

// IsValid reports whether c is a known backlog category, or the empty string
// (uncategorized).
func (c BacklogCategory) IsValid() bool {
	switch c {
	case "", BacklogCategoryBugfix, BacklogCategoryFeature, BacklogCategoryChore, BacklogCategoryRefactor:
		return true
	}
	return false
}

// AcCriteriaJSON is the JSON-serialized form of []AcCriterion stored in the DB.
// Using a named type prevents silently passing Description or other string fields
// where serialized AC criteria are expected.
type AcCriteriaJSON string

// AcCriteriaJSONEmpty is the zero value — an empty criteria list.
const AcCriteriaJSONEmpty AcCriteriaJSON = ""

// Parse deserializes the criteria from JSON.
func (j AcCriteriaJSON) Parse() ([]AcCriterion, error) {
	return ParseAcCriteria(j)
}

// IsEmpty reports whether j contains no criteria JSON.
func (j AcCriteriaJSON) IsEmpty() bool { return j == "" }

// AcCriterion is a single acceptance criterion for a backlog item.
type AcCriterion struct {
	Index  int      `json:"index"`
	Text   string   `json:"text"`
	Status AcStatus `json:"status"` // pending, in_progress, done, fail, waived
	Note   string   `json:"note,omitempty"`
	// WaiverReason is the mandatory justification when Status is waived.
	WaiverReason string `json:"waiver_reason,omitempty"`
	// WaivedBy and WaivedAt record who waived (AcActor.Label) and when (RFC 3339 UTC); display
	// copies of the authoritative AcAuditEvent row.
	WaivedBy string `json:"waived_by,omitempty"`
	WaivedAt string `json:"waived_at,omitempty"`
	// OwnerKeptTextHash is CriterionTextHash of the text the owner chose to keep
	// required; only the owner-keep writer sets it.
	OwnerKeptTextHash string `json:"owner_kept_text_hash,omitempty"`
}

// IsOwnerKept reports that the owner declined to waive this text, so it is not asked again.
func (c AcCriterion) IsOwnerKept() bool {
	return c.OwnerKeptTextHash != "" && c.OwnerKeptTextHash == CriterionTextHash(c.Text)
}

// ParseAcCriteria deserializes acceptance criteria from a JSON string.
func ParseAcCriteria(raw AcCriteriaJSON) ([]AcCriterion, error) {
	if raw == "" {
		return nil, nil
	}
	var criteria []AcCriterion
	if err := json.Unmarshal([]byte(raw), &criteria); err != nil {
		return nil, err
	}
	// Colliding indexes cannot identify a criterion, so number those lists by position.
	// Unique indexes, gaps included, are kept.
	seen := make(map[int]bool, len(criteria))
	for _, c := range criteria {
		seen[c.Index] = true
	}
	if len(seen) < len(criteria) {
		for i := range criteria {
			criteria[i].Index = i
		}
	}
	return criteria, nil
}

// AcPosition returns the slice position of the criterion numbered index, or -1. That number is
// what every surface prints, so callers must not use it as a slice position directly.
func AcPosition(criteria []AcCriterion, index int) int {
	return slices.IndexFunc(criteria, func(c AcCriterion) bool { return c.Index == index })
}

// AcNumbers lists the criteria's printed numbers, in slice order.
func AcNumbers(criteria []AcCriterion) []int {
	numbers := make([]int, len(criteria))
	for i, c := range criteria {
		numbers[i] = c.Index
	}
	return numbers
}

// SerializeAcCriteria serializes acceptance criteria to an AcCriteriaJSON value.
func SerializeAcCriteria(criteria []AcCriterion) (AcCriteriaJSON, error) {
	b, err := json.Marshal(criteria)
	if err != nil {
		return "", err
	}
	return AcCriteriaJSON(b), nil
}

// ReviewOutcome is a typed verdict outcome value (PASS, FAIL, PARTIAL, UNVERIFIABLE).
type ReviewOutcome string

const (
	ReviewOutcomePass         ReviewOutcome = "PASS"
	ReviewOutcomeFail         ReviewOutcome = "FAIL"
	ReviewOutcomePartial      ReviewOutcome = "PARTIAL"
	ReviewOutcomeUnverifiable ReviewOutcome = "UNVERIFIABLE"
)

// IsValid reports whether o is a recognised review outcome.
func (o ReviewOutcome) IsValid() bool {
	switch o {
	case ReviewOutcomePass, ReviewOutcomeFail, ReviewOutcomePartial, ReviewOutcomeUnverifiable:
		return true
	}
	return false
}

// Backward-compatible aliases so callers can be migrated incrementally.
// Prefer ReviewOutcome* constants in new code.
const (
	ReviewVerdictPass         = ReviewOutcomePass
	ReviewVerdictFail         = ReviewOutcomeFail
	ReviewVerdictPartial      = ReviewOutcomePartial
	ReviewVerdictUnverifiable = ReviewOutcomeUnverifiable
)

// CriterionVerdict holds the review outcome for a single acceptance criterion.
type CriterionVerdict struct {
	CriterionIndex int           `json:"criterion_index"`
	Outcome        ReviewOutcome `json:"outcome"`
	Evidence       string        `json:"evidence"`
	// FailureClass says why a non-PASS criterion did not pass; empty means NOT_DONE.
	FailureClass FailureClass `json:"failure_class,omitempty"`
	// ProposedWaiver is the reviewer's recommendation that the owner waive this criterion.
	ProposedWaiver bool `json:"proposed_waiver,omitempty"`
}

// FailureClass separates "the worker has more to do" from reasons more rework cannot fix.
type FailureClass string

const (
	FailureClassNotDone          FailureClass = "NOT_DONE"
	FailureClassCannotVerify     FailureClass = "CANNOT_VERIFY"
	FailureClassUnrelatedFailure FailureClass = "UNRELATED_FAILURE"
	FailureClassEnvironmental    FailureClass = "ENVIRONMENTAL"
	FailureClassWrongBranch      FailureClass = "WRONG_BRANCH"
	FailureClassUnattainable     FailureClass = "UNATTAINABLE"
)

// IsValid reports whether c is a known class; the empty class is valid and means NOT_DONE.
func (c FailureClass) IsValid() bool {
	switch c {
	case "", FailureClassNotDone, FailureClassCannotVerify, FailureClassUnrelatedFailure,
		FailureClassEnvironmental, FailureClassWrongBranch, FailureClassUnattainable:
		return true
	}
	return false
}

// NeedsOwner reports whether another worker round cannot resolve this verdict, so the owner
// must decide (waive, fix the environment, or correct the criterion).
func (v CriterionVerdict) NeedsOwner() bool {
	if v.Outcome == ReviewOutcomePass {
		return false
	}
	return v.ProposedWaiver || (v.FailureClass != "" && v.FailureClass != FailureClassNotDone)
}

// AggregateOutcome computes the overall outcome from a slice of CriterionVerdicts.
// Priority (highest to lowest): FAIL > PARTIAL > UNVERIFIABLE > PASS.
// Returns FAIL when the slice is empty to prevent auto-approval of empty reviews.
func AggregateOutcome(verdicts []CriterionVerdict) ReviewOutcome {
	if len(verdicts) == 0 {
		// No criteria evaluated — treat as FAIL, not PASS, to prevent auto-approval
		// of reviews that somehow bypassed the non-empty validation in submit_review_verdict.
		return ReviewOutcomeFail
	}

	hasFail := false
	hasPartial := false
	hasUnverifiable := false

	for _, v := range verdicts {
		switch v.Outcome {
		case ReviewOutcomeFail:
			hasFail = true
		case ReviewOutcomePartial:
			hasPartial = true
		case ReviewOutcomeUnverifiable:
			hasUnverifiable = true
		}
	}

	switch {
	case hasFail:
		return ReviewOutcomeFail
	case hasPartial:
		return ReviewOutcomePartial
	case hasUnverifiable:
		return ReviewOutcomeUnverifiable
	default:
		return ReviewOutcomePass
	}
}

// validTransitions is the authoritative state machine transition table.
// idea→ready is a fast-track for items that already have AC written; items
// needing AC work should go idea→refining→ready instead.
var validTransitions = map[BacklogStatus]map[BacklogStatus]bool{
	BacklogStatusIdea: {
		BacklogStatusReady:    true,
		BacklogStatusRefining: true,
		BacklogStatusArchived: true,
	},
	BacklogStatusRefining: {
		BacklogStatusIdea:     true, // backward: re-triage
		BacklogStatusReady:    true,
		BacklogStatusArchived: true,
	},
	BacklogStatusReady: {
		BacklogStatusInProgress: true,
		BacklogStatusQueued:     true, // WIP cap hit at spawn time
		BacklogStatusIdea:       true, // backward: re-triage
		BacklogStatusRefining:   true, // backward: refine ACs
		BacklogStatusArchived:   true,
	},
	BacklogStatusQueued: {
		BacklogStatusInProgress: true, // dequeued: WIP slot freed up
		BacklogStatusReady:      true, // backward: manually un-queue
		BacklogStatusIdea:       true, // backward: re-triage from scratch
		BacklogStatusArchived:   true,
	},
	BacklogStatusInProgress: {
		BacklogStatusReview:   true,
		BacklogStatusReady:    true,
		BacklogStatusRefining: true, // backward: refine ACs/plan
		BacklogStatusIdea:     true, // backward: re-triage from scratch
	},
	BacklogStatusReview: {
		BacklogStatusPRPending:  true,
		BacklogStatusDone:       true,
		BacklogStatusInProgress: true,
		BacklogStatusReady:      true, // backward: re-spawn without re-triaging
		BacklogStatusRefining:   true, // backward: refine ACs/plan
		BacklogStatusIdea:       true, // backward: re-triage from scratch
	},
	BacklogStatusPRPending: {
		BacklogStatusDone:       true,
		BacklogStatusInProgress: true,
		BacklogStatusReview:     true,
		BacklogStatusReady:      true, // backward
		BacklogStatusRefining:   true, // backward
		BacklogStatusIdea:       true, // backward
	},
	BacklogStatusDone: {
		BacklogStatusReview:     true,
		BacklogStatusArchived:   true,
		BacklogStatusInProgress: true, // backward
		BacklogStatusReady:      true, // backward
		BacklogStatusRefining:   true, // backward
		BacklogStatusIdea:       true, // backward
	},
	BacklogStatusArchived: {
		BacklogStatusIdea: true,
	},
}

// CanTransitionBacklog reports whether a transition from one backlog status to another is permitted.
func CanTransitionBacklog(from, to BacklogStatus) bool {
	targets, ok := validTransitions[from]
	if !ok {
		return false
	}
	return targets[to]
}

// ValidTransitions returns a deep copy of the authoritative transition table.
// Callers that need a local snapshot (e.g. for concurrent reads without repeated
// map lookups) should call this once at construction time.
func ValidTransitions() map[BacklogStatus]map[BacklogStatus]bool {
	out := make(map[BacklogStatus]map[BacklogStatus]bool, len(validTransitions))
	for from, targets := range validTransitions {
		inner := make(map[BacklogStatus]bool, len(targets))
		for to, v := range targets {
			inner[to] = v
		}
		out[from] = inner
	}
	return out
}

// Sentinel errors for transition guards.
var (
	ErrACRequired                   = errors.New("acceptance criteria required before marking ready")
	ErrPlanRequired                 = errors.New("plan must be approved or skip_planning must be true before spawning work session")
	ErrPlanArtifactsRequired        = errors.New("plan artifacts path is required when planning is not skipped")
	ErrPlanArtifactsMissing         = errors.New("plan artifacts path is recorded but no longer exists on disk — re-run triage")
	ErrVerdictRequired              = errors.New("PASS verdict or manual override required before marking done")
	ErrCodeNotOnMain                = errors.New("code changes must actually be on main (merged locally or via a merged PR) before marking done; provide override_reason to bypass")
	ErrUnresolvedBlockers           = errors.New("item has one or more blockers that have not reached done")
	ErrVerdictClearRequiredForReady = errors.New("item has a recorded PASS verdict; provide override_reason to send it back to ready anyway")
	// ErrTransitionNotAllowed: the workflow engine's graph has no enabled edge for the requested transition.
	ErrTransitionNotAllowed = errors.New("transition not allowed by the workflow graph")
)

// BacklogItemTransitionInput carries the fields needed by TransitionGuard.
type BacklogItemTransitionInput struct {
	// ItemID is the BacklogItem's own ID (string form, matching
	// backlogdto.BacklogItemData.ID). Added for Epic 2.4's
	// ConfiguredWorkflowEngine.PendingGates, which must look up a stateful
	// gate's persisted GateSatisfactionRecord by (item, gate) — TransitionGuard
	// itself never reads this field. Zero value ("") is safe for every
	// existing caller that only exercises TransitionGuard/DefaultWorkflowEngine.
	ItemID            string
	Status            BacklogStatus
	AcCriteria        AcCriteriaJSON // serialized acceptance criteria
	PlanApproved      bool
	SkipPlanning      bool
	PlanArtifactsPath string        // path to plan artifacts written by triage session
	OverallOutcome    ReviewOutcome // from linked ReviewVerdict
	OverrideReason    string
	// HasUnshippedCode is true when a work session committed code
	// (LastCommitSha != "") that has not been verified to actually be on main —
	// locally (merged/committed directly) or remotely (merged PR, pulled or not).
	// A PrURL alone does NOT clear this: an open, unmerged, or later-reverted PR
	// still has PrURL set, so it was never proof the code shipped. The
	// review→done guard uses this to block premature done transitions.
	HasUnshippedCode bool
	// HasUnresolvedBlockers is true when this item has at least one
	// BacklogItemDependency where the blocker has not reached done. The
	// ready/queued->in_progress guard uses this to keep a gated item from
	// being dequeued/started ahead of its blocker. Callers populate this via
	// a batched query (see DequeueNextQueuedItems) rather than a per-item
	// lookup.
	HasUnresolvedBlockers bool
	// PlanArtifactsPathMissing is true when PlanArtifactsPath is non-empty but
	// the directory it names no longer exists on disk (e.g. a triage worktree
	// was cleaned up after the item went terminal and then got reopened). This
	// package does no I/O itself (see the package doc comment) — the caller
	// performs the os.Stat and sets this field, the same pattern
	// HasUnresolvedBlockers already uses for its own caller-side query.
	PlanArtifactsPathMissing bool
}

// TransitionGuard validates business rules before a status transition.
// It returns nil when the transition is allowed, or a sentinel error when a
// guard condition is violated. It does NOT check CanTransition — callers must
// invoke CanTransition separately if structural validity is also required.
func TransitionGuard(item BacklogItemTransitionInput, to BacklogStatus) error {
	from := item.Status

	switch {
	case from == BacklogStatusIdea && to == BacklogStatusReady:
		criteria, err := ParseAcCriteria(item.AcCriteria)
		if err != nil || len(criteria) == 0 {
			return ErrACRequired
		}
		return nil

	case from == BacklogStatusReady && to == BacklogStatusInProgress,
		from == BacklogStatusQueued && to == BacklogStatusInProgress:
		if item.HasUnresolvedBlockers {
			return ErrUnresolvedBlockers
		}
		if !item.PlanApproved && !item.SkipPlanning {
			return ErrPlanRequired
		}
		if item.PlanApproved && !item.SkipPlanning && item.PlanArtifactsPath == "" {
			return ErrPlanArtifactsRequired
		}
		if item.PlanApproved && !item.SkipPlanning && item.PlanArtifactsPathMissing {
			return ErrPlanArtifactsMissing
		}
		return nil

	case from == BacklogStatusRefining && to == BacklogStatusReady:
		criteria, err := ParseAcCriteria(item.AcCriteria)
		if err != nil || len(criteria) == 0 {
			return ErrACRequired
		}
		return nil

	case (from == BacklogStatusReview || from == BacklogStatusPRPending) && to == BacklogStatusReady:
		// Backward "re-spawn without re-triaging" edge. Without this guard, an
		// item that already has a recorded PASS verdict can be sent back to
		// ready and get permanently stuck: report_pr_created only accepts
		// review/pr_pending, so the item can never complete that RPC again
		// without a status transition first. Scoped to review/pr_pending only —
		// must not affect the unrelated done->ready backward edge.
		if item.OverrideReason != "" {
			return nil
		}
		if item.OverallOutcome == ReviewOutcomePass {
			return ErrVerdictClearRequiredForReady
		}
		return nil

	case to == BacklogStatusDone:
		// Applies to both review->done and pr_pending->done — the only two edges
		// in validTransitions that reach "done". Previously this guard only
		// matched from == BacklogStatusReview, so a pr_pending item could be
		// marked done (e.g. via a manual "Approve" click) with no verdict/shipped
		// check at all: found live when a real backlog item reached done while
		// its GitHub PR was still open with merge conflicts, permanently
		// orphaning that PR from ReconcilePRPending's monitoring (which only
		// polls pr_pending-status items). The automated ReconcilePRPending path
		// that legitimately drives pr_pending->done already verifies
		// IsPRMerged() itself before calling this transition, so it always
		// carries a genuine PASS verdict and shipped code — this guard does not
		// change its behavior, only closes the gap for other callers.
		if item.OverrideReason != "" {
			return nil
		}
		if item.OverallOutcome != ReviewOutcomePass {
			return ErrVerdictRequired
		}
		if item.HasUnshippedCode {
			return ErrCodeNotOnMain
		}
		return nil

	default:
		// All other permitted transitions have no additional guards. This
		// also covers every edge into/out of a custom stage: per the
		// "BacklogStatus becomes the open stage-slug type" decision (Epic
		// 2.1, Story 2.1.3e), a custom stage does not automatically inherit
		// any of the built-in guards above — an edge-specific guard for a
		// custom stage is an explicit opt-in a future epic would add as its
		// own case, not something this default should infer.
		return nil
	}
}
