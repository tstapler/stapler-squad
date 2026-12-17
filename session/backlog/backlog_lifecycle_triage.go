package backlog

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// TriageRespawner can automatically re-trigger triage for a backlog item whose
// most recent triage-role ItemSession orphaned (StuckReasonOrphanedTriage —
// reconcileOrphanedTriageItems found the session still open long after it
// should have finished, tombstoned it, and marked the item stuck). Before this
// existed, orphaned_triage was detection-and-notify only, exactly like
// StuckReasonAbandonedReview before ReviewRespawner: a human had to notice the
// one-time notification and manually re-trigger triage (confirmed live
// 2026-07-27, docs/tasks/backlog-feature-improvement.md — items 4f03de7b and
// 505fb733 sat in "idea" for 2 days this way). Implemented outside this
// package (BacklogService owns TriggerTriage, the RPC-shaped entry point that
// already knows how to tombstone/re-trigger triage safely) and wired via
// SetTriageRespawner, mirroring StaleWorkRemediator/ReviewRespawner exactly.
type TriageRespawner interface {
	// AutoRespawnTriage re-triggers triage for itemID. No-op (nil error) if
	// the item already moved off "idea" by the time this runs (e.g. a human
	// already re-triggered triage manually, or the item was otherwise
	// resolved) — mirrors AutoRespawnReview's identical staleness guard.
	AutoRespawnTriage(ctx context.Context, itemID string) error

	// IsTriageLive reports whether the implementer (BacklogService) itself still
	// has a headless triage call genuinely in flight for itemID. Added for
	// reconcileOrphanedTriageItems' shape-1 staleness gate (BUG-055): a headless
	// triage session has no live tmux instance to query, so before this existed
	// that gate had no way to tell a session still open past
	// liveness.MaxHeadlessTriageSessionStaleness because it's genuinely still running
	// apart from one that's actually dead — it assumed the latter unconditionally.
	IsTriageLive(itemID string) bool

	// IsRetriagePointless reports whether itemID's title/description/acceptance
	// criteria are unchanged since its last completed triage — i.e. AutoRespawnTriage
	// would immediately self-skip (server/services' unchangedRetriageSkipReason)
	// rather than attempt a real triage call. Added so
	// retryOrphanedTriageWithBackoffGate can recognize this deterministic dead end
	// BEFORE spending the shared remediation budget on it, mirroring the existing
	// fan-out/cost-ceiling check just above its own call site: without this, the
	// backoff schedule burns its full ~4.5-day fast schedule plus two 7-day cold
	// retries on a guaranteed no-op, then permanently parks with a "use Reset to
	// try again automatically" notification that doesn't name the real blocker and,
	// if followed, would just restart the identical no-op loop (confirmed live on
	// items 404b362c — stuck since 2026-10-16 — and ec050b7d — stuck 41+ days).
	IsRetriagePointless(ctx context.Context, itemID string) bool
}

// latestTriageSession returns the most recent triage-role ItemSession (by
// CreatedAt), regardless of whether it has ended yet, or nil if none exists.
// Shared by reconcileOrphanedTriageItems (which needs both the open-and-stale
// and already-ended cases) and reconcilePlanNotApprovedItems (which only
// needs to check whether the latest attempt left a usable result behind).
func latestTriageSession(sessions []backlogdto.ItemSessionSummary) *backlogdto.ItemSessionSummary {
	var latest *backlogdto.ItemSessionSummary
	for i := range sessions {
		if sessions[i].Role != instance.SessionRoleTriage {
			continue
		}
		if latest == nil || sessions[i].CreatedAt.After(latest.CreatedAt) {
			latest = &sessions[i]
		}
	}
	return latest
}

// TriageEndReasonFanoutCeiling is the ItemSession.EndReason server/services'
// classifyHeadlessCallError records for headless.ErrFanoutCeilingExceeded.
const TriageEndReasonFanoutCeiling = "fanout_ceiling"

// TriageEndReasonCostCeiling is the end_reason for headless.ErrCostCeilingExceeded.
const TriageEndReasonCostCeiling = "cost_ceiling"

// ReviewEndReasonCapabilitySelfCheckFailed is the end_reason of a review spawn refused
// because the codebase-read capability self-check failed (the spawn fails loudly instead
// of recording an UNVERIFIABLE verdict).
const ReviewEndReasonCapabilitySelfCheckFailed = "capability_self_check_failed"

// ReviewEndReasonCodebaseDirMissing is the end_reason of a review spawn refused because
// no diff could be computed and the codebase-read directory does not exist on disk.
const ReviewEndReasonCodebaseDirMissing = "codebase_dir_missing"

// TriageEndReasonParseError is the end_reason when the triage call returned but its
// output held no parseable result.
const TriageEndReasonParseError = "parse_error"

// MaxConsecutiveTriageParseErrors is how many back-to-back parse_error triage sessions
// stop auto-respawn; a manual TriggerTriage is unaffected.
const MaxConsecutiveTriageParseErrors = 2

// consecutiveTriageParseErrors counts the newest triage sessions, back to the first one
// that did not end in parse_error.
func consecutiveTriageParseErrors(sessions []backlogdto.ItemSessionSummary) int {
	var triage []backlogdto.ItemSessionSummary
	for _, s := range sessions {
		if s.Role == instance.SessionRoleTriage {
			triage = append(triage, s)
		}
	}
	sort.Slice(triage, func(i, j int) bool { return triage[i].CreatedAt.After(triage[j].CreatedAt) })
	n := 0
	for _, s := range triage {
		if s.EndReason != TriageEndReasonParseError {
			break
		}
		n++
	}
	return n
}

// TriageEndReasonOther is the catch-all end_reason for unclassified headless failures;
// only this bucket carries ItemSession.ErrorDetail.
const TriageEndReasonOther = "other"

// triageEndReasonOrUnknown formats a persisted ItemSession.EndReason (the
// errType bucket TriggerTriage's classifyHeadlessCallError writes via
// UpdateItemSessionEndedWithReason — server/services/backlog_service_triage.go)
// for a human-facing stuck-reason message. Falls back to "unknown" rather than
// rendering an empty parenthetical: a session can also end via the plain
// UpdateItemSessionEnded path (no errType classification recorded — e.g. a
// legacy row predating classifyHeadlessCallError, or the shutdown-respawn
// carve-out having already routed the "shutdown" bucket away before this is
// ever reached), and "ended () without..." would read as a rendering bug
// rather than a genuinely uncategorized failure.
func triageEndReasonOrUnknown(endReason string) string {
	if endReason == "" {
		return "unknown"
	}
	return endReason
}

// triageEndReasonWithDetail is triageEndReasonOrUnknown plus, for the unclassified
// "other" bucket, the persisted error_detail — so the stuck context names the actual
// failure instead of just the bucket.
func triageEndReasonWithDetail(endReason, errorDetail string) string {
	out := triageEndReasonOrUnknown(endReason)
	if endReason == TriageEndReasonOther && errorDetail != "" {
		out += ": " + errorDetail
	}
	return out
}

const (
	// batchParkThreshold parkings within batchParkWindow suggest a shared root cause
	// (e.g. a bulk import hitting one infrastructure fault) rather than independent failures.
	batchParkThreshold = 3
	batchParkWindow    = 10 * time.Minute
)

// parkBurstTracker counts distinct items parked inside a sliding window and fires at most
// once per window. In-memory only: a restart resets it, acceptable for a best-effort heads-up.
type parkBurstTracker struct {
	mu          sync.Mutex
	parkedAt    map[string]time.Time // itemID -> latest park time
	lastFiredAt time.Time
}

// record notes itemID parked at now, drops items older than window, and reports how many
// distinct items are in the window and whether the caller should escalate (threshold reached
// and nothing fired within the last window).
func (p *parkBurstTracker) record(itemID string, now time.Time, window time.Duration, threshold int) (count int, fire bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.parkedAt == nil {
		p.parkedAt = make(map[string]time.Time)
	}
	cutoff := now.Add(-window)
	for id, t := range p.parkedAt {
		if !t.After(cutoff) {
			delete(p.parkedAt, id)
		}
	}
	p.parkedAt[itemID] = now
	count = len(p.parkedAt)
	if count >= threshold && now.Sub(p.lastFiredAt) >= window {
		p.lastFiredAt = now
		return count, true
	}
	return count, false
}

// recordTriageParkAndMaybeEscalate emits one aggregated notification, on top of the
// per-item ones, when batchParkThreshold distinct items have parked within the window.
// It fires at most once per window so a bulk import yields one batch alert.
func (l *BacklogLifecycleListener) recordTriageParkAndMaybeEscalate(itemID string, now time.Time) {
	count, fire := l.triageParks.record(itemID, now, batchParkWindow, batchParkThreshold)
	if !fire {
		return
	}
	l.notify("",
		"Multiple auto-triage retries exhausted",
		fmt.Sprintf("%d items hit the auto-triage retry cap within %d minutes — they may share a root cause. Check item_sessions.error_detail for end_reason='other' (see docs/how-to/debug-with-logs.md), then Reset the items.", count, int(batchParkWindow.Minutes())),
		8,
		true, true,
	)
}

// reconcileOrphanedTriageItems flags items gated on plan approval (no
// SkipPlanning, no PlanApproved) whose most recent triage-role ItemSession
// never left a usable plan behind. Originally scoped to idea-status items
// only; generalized 2026-08-03 (docs/tasks/backlog-feature-improvement.md)
// after item be676dab sat 22h+ stuck with a null triageResult: its triage
// session ran 8h52m and produced nothing usable, but the item had already
// advanced from idea to queued (via the WIP cap) before that mattered, which
// put it entirely outside this detector's old status==idea-only scope —
// reconcilePlanNotApprovedItems flagged it too, but treated it identically to
// the normal "plan generated, awaiting your review" wait, with no
// distinction and no automated retry path. The key generalization: this
// detector now keys off "item lacks an approved/skippable plan and lacks a
// usable triage result" rather than "item status == idea" — a superset that
// still covers the original idea-status shapes unchanged.
//
// Deliberately NOT generalized to "ready" status: TriggerTriage only ever
// transitions idea->ready immediately after a successful *parse* of the
// headless call's output (see its cleanupCtx block) — that transition is
// NOT additionally gated on the subsequent TriageResult persist write also
// succeeding (persistFailures there only drives a one-time notification, not
// a rollback), so a transient persist failure can in principle still leave a
// ready item with an empty TriageResult on its latest session. That's a
// real, pre-existing gap (nothing today detects "ready" items at all), but
// one step further down the pipeline than this generalization's scope —
// tracked separately rather than folded in here. idea and queued are the two
// statuses this detector understands today.
//
// Three shapes share this one detector and StuckReason:
//
//  1. Still open and stale (idea only) — the triage process crashed, was
//     killed, or a server restart happened mid-triage before the completion
//     goroutine ever ran. Previously this class of failure was only caught by
//     tombstoneOrphanTriageSessions (same package, server/services/
//     backlog_service_triage.go), and only when a human manually re-triggered
//     triage on the item; this is the standing-sweep equivalent. Pure staleness
//     gate — no liveness checker — matching reconcileStaleWorkSessions' established
//     pattern for the closest analogous detector in this file: a headless triage
//     call can legitimately run up to triageCallBudget (3h) now, so per-tick
//     liveness signals are noisy here; staleness alone is the reliable signal.
//     Headless-triage sessions (the common case) get the shorter
//     liveness.MaxHeadlessTriageSessionStaleness (3h15m)
//     rather than the general-purpose liveness.MaxWorkSessionStaleness (2h): an open
//     headless row found later reliably means dead, not slow (see that constant's
//     doc comment). Not generalized beyond idea: nothing in this codebase creates
//     a new triage-role session while an item is queued, so an open session found
//     on a queued item would be an unmodeled anomaly, not this shape.
//  2. Already ended, idea-status item never left idea — the headless call errored,
//     or returned output ParseHeadlessTriageResult rejected (e.g. a premature-
//     completion status message instead of the final JSON block — see
//     docs/tasks/backlog-feature-improvement.md's 2026-07-30 entry for the live
//     incident, item 04089969, this shape was added for). Unlike shape 1, no
//     staleness wait is needed: TriggerTriage always attempts the idea->ready
//     transition immediately after a successful parse, so a triage session with
//     EndedAt set while the item is still in idea is an unambiguous "triage did
//     not succeed" signal, not a race with an in-flight write.
//  3. Already ended, item advanced past idea (queued) while still gated (no
//     SkipPlanning, no PlanApproved) and the ended session left no usable
//     TriageResult — the 2026-08-03 generalized shape. Unlike shape 2, "ended"
//     alone isn't the signal (a queued item legitimately has an ended,
//     SUCCESSFUL triage session behind it in the common case — that's a normal,
//     working-as-designed wait for human plan approval, not a failure): this
//     shape additionally requires the latest session's TriageResult be empty.
//
// Best-effort: query/notify failures are logged, never returned.
//
// Pre-existing complexity relocated verbatim by the backlog_lifecycle.go split
// (session/backlog_lifecycle_triage.go); not introduced by that split.
//
//nolint:gocognit,gocyclo // see above
func (l *BacklogLifecycleListener) reconcileOrphanedTriageItems(ctx context.Context, er *session.EntRepository) {
	items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{
		Statuses: []string{string(domain.BacklogStatusIdea), string(domain.BacklogStatusQueued)},
	})
	if err != nil {
		log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems list error", "error", err)
		return
	}

	for _, item := range items {
		sessions, sessErr := l.storage.ListItemSessions(ctx, item.ID)
		if sessErr != nil {
			log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems ListItemSessions failed", "item", item.ID, "error", sessErr)
			continue
		}
		// Find the most recent triage-role session regardless of whether it has
		// ended yet — shape 1 above needs the open-and-stale case, shapes 2/3 need
		// the already-ended case, and all three only ever care about the single
		// latest attempt (an older, already-superseded session should never
		// re-trigger this detector).
		latestTriage := latestTriageSession(sessions)
		if latestTriage == nil {
			continue // no triage session has ever run for this item
		}

		// durable-guidance-request AC2/Story 5.1.3: a triage session that ended
		// (or is sitting open) with an open GuidanceRequest against this item is
		// expected once triage_guidance_halt is on — it deliberately halted to
		// ask instead of guessing — not an anomaly. Skip it entirely this tick
		// rather than tombstoning/MarkStuck-ing it, which would retry-with-
		// backoff-penalize a legitimately-halted item and defeat the halt.
		if _, pendingCount, _, guidanceErr := l.storage.ListPendingGuidanceRequests(ctx, domain.RequestScopeBacklogItem, item.ID, 0); guidanceErr != nil {
			log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems ListPendingGuidanceRequests failed", "item", item.ID, "error", guidanceErr)
		} else if pendingCount > 0 {
			continue
		}

		isIdea := item.Status == string(domain.BacklogStatusIdea)

		var reasonDetail string
		if latestTriage.EndedAt == nil {
			// Shape 1: still open. Staleness gate as before — idea only, see doc
			// comment above for why this isn't generalized to queued.
			if !isIdea {
				continue
			}
			isHeadless := domain.IsHeadlessRole(latestTriage.SessionUUID, domain.HeadlessRoleTriage)
			staleness := liveness.MaxWorkSessionStaleness
			if isHeadless {
				// Shape A (liveness.LivenessKindDurationBudget), keyed BacklogStatusIdea — Epic 1.4,
				// Story 1.4.1. Nil-guarded: an unwired/unresolvable engine falls back to the
				// literal liveness.MaxHeadlessTriageSessionStaleness constant, unchanged from before.
				staleness = liveness.MaxHeadlessTriageSessionStaleness
				if l.livenessEngine != nil {
					if def, defErr := l.livenessEngine.LivenessFor(domain.BacklogStatusIdea, backlogdto.PipelineMode(item.PipelineMode)); defErr == nil && !def.IsNoTimeout() {
						staleness = def.StalenessThreshold()
					}
				}
			}
			if time.Since(latestTriage.CreatedAt) <= staleness {
				continue // still plausibly running
			}

			// Past staleness is no longer sufficient on its own for a headless session
			// (BUG-055): consult IsTriageLive, the same liveness record
			// tombstoneOrphanTriageSessions already trusts, before tombstoning a call
			// that may genuinely still be running (the staleness margin above is
			// defense-in-depth, not a substitute — see that constant's doc comment).
			// No equivalent check exists for a non-headless (tmux-backed) session; that
			// gap is unchanged from before this fix.
			if isHeadless {
				if respawner := l.getTriageRespawner(); respawner != nil && respawner.IsTriageLive(item.ID) {
					continue // genuinely still running past staleness; don't tombstone a live call
				}
			}

			// Tombstone the dead row now rather than leaving it open until a human
			// manually re-triggers triage (the only other path that closes it, via
			// tombstoneOrphanTriageSessions in server/services). Past staleness with no
			// live record IS the confirmed-dead signal for this detector.
			if endErr := l.storage.UpdateItemSessionEnded(ctx, latestTriage.ID, time.Now()); endErr != nil { //nolint:silenttransition best-effort tombstone; MarkStuck+notify below runs unconditionally regardless of this write's outcome, so the item is surfaced either way
				log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems UpdateItemSessionEnded failed", "item", item.ID, "session", latestTriage.ID, "error", endErr)
			}
			reasonDetail = fmt.Sprintf("triage session %s still open after %s", latestTriage.SessionUUID, staleness)
		} else {
			// Already ended. The shutdown carve-out applies to both shape 2 (idea)
			// and shape 3 (queued) identically — a self-inflicted, zero-evidence
			// event either way.
			if latestTriage.EndReason == "shutdown" { // must match classifyHeadlessCallError's bucket name (server/services/backlog_service_triage.go)
				// The prior attempt was killed by our OWN graceful shutdown (a routine
				// deploy restart cancelling s.shutdownCtx mid-call, not a failure of
				// triage itself — see classifyHeadlessCallError). That carries zero
				// evidence retrying would fail, so treat it as "never happened" rather
				// than feeding it into MarkStuck/RemediationDue's exponential backoff
				// (30m/2h/8h/.../72h, sized for OOM-crash bursts): respawn immediately,
				// silently, with no remediation-attempt penalty and no user-facing
				// "may be stuck" notification for what is an expected, self-inflicted event.
				respawner := l.getTriageRespawner()
				if respawner != nil {
					log.Info("[BacklogLifecycle] item triage session orphaned by graceful shutdown, respawning immediately with no penalty", "item", item.ID, "session", latestTriage.SessionUUID)
					go func(itemID string) {
						if err := respawner.AutoRespawnTriage(l.shutdownCtx, itemID); err != nil {
							log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems shutdown-respawn failed", "item", itemID, "error", err)
						}
					}(item.ID)
				}
				continue
			}

			if isIdea {
				// An open transition_denied from idea means triage finished and its
				// idea->ready write is waiting on the engine (Story 1.5.8): not an
				// orphan, so do not mark it or retry triage.
				if l.heldByTransitionDenial(ctx, &item, "orphaned_triage") {
					continue
				}
				// Shape 2: already ended, item still in idea. Nothing to tombstone —
				// TriggerTriage's own goroutine already called UpdateItemSessionEnded.
				// EndReason carries classifyHeadlessCallError's bucket
				// (server/services/backlog_service_triage.go) — surface it so the
				// operator (and any future automated remediation) sees the actual
				// failure category instead of a generic "ended" message with no
				// diagnostic value. See triageEndReasonOrUnknown's doc comment for
				// why an empty EndReason still renders instead of being omitted.
				reasonDetail = fmt.Sprintf("triage session %s ended (%s) without moving the item out of idea",
					latestTriage.SessionUUID, triageEndReasonWithDetail(latestTriage.EndReason, latestTriage.ErrorDetail))
			} else {
				// Shape 3 (generalized): item advanced past idea (queued) but is
				// still gated on plan approval, and its most recent triage session
				// left no usable plan. An item that IS gated but DOES have a real
				// plan (or has SkipPlanning/PlanApproved set) is
				// reconcilePlanNotApprovedItems' normal "awaiting human review"
				// case, not this detector's concern.
				if item.SkipPlanning || item.PlanApproved || latestTriage.TriageResult != "" {
					continue
				}
				reasonDetail = fmt.Sprintf("triage session %s ended (%s) with no usable plan while item was gated on plan approval (status=%s)",
					latestTriage.SessionUUID, triageEndReasonOrUnknown(latestTriage.EndReason), item.Status)
			}
		}

		applied, markErr := er.MarkStuck(ctx, item.ID, domain.StuckReasonOrphanedTriage, domain.BacklogStatus(item.Status), reasonDetail)
		if markErr != nil {
			log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems MarkStuck failed", "item", item.ID, "error", markErr)
			continue
		}
		if !applied {
			continue
		}
		rows, findErr := er.FindOpenStuckStates(ctx)
		if findErr != nil {
			log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems FindOpenStuckStates failed", "item", item.ID, "error", findErr)
			continue
		}
		row, ok := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonOrphanedTriage)
		if !ok || row.NotifiedAt != nil {
			continue
		}

		log.Warn("[BacklogLifecycle] item triage session orphaned", "item", item.ID, "session", latestTriage.SessionUUID, "reason", reasonDetail)
		l.notify(item.ID,
			"Triage may be stuck",
			fmt.Sprintf("%s — its triage session ended without producing a usable plan and nothing is running. Re-trigger triage or investigate.", item.Title),
			8,            // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			false, false, // urgent, important — routine stuck-poll, matches "Work session may be stuck"
		)
		if _, notifyErr := er.MarkStuckNotified(ctx, item.ID, domain.StuckReasonOrphanedTriage); notifyErr != nil {
			log.Warn("[BacklogLifecycle] reconcileOrphanedTriageItems MarkStuckNotified failed", "item", item.ID, "error", notifyErr)
		}
	}
	// No resolve pass needed here: selfHealStuck (status-anchored) clears this
	// reason once the item leaves idea/queued — i.e. once triage is
	// re-triggered and succeeds (idea->ready), or the item is otherwise resolved.
}

// reconcileOrphanedTriageRemediation retries triage for every open
// orphaned_triage stuck row still anchored at "idea" — the periodic
// counterpart to reconcileOrphanedTriageItems' detection-and-notify pass
// above, which only ever fires once per orphaned session (the triage
// ItemSession it tombstones never reopens, so the detector has nothing left
// to re-observe on later ticks). Without this, an orphaned_triage row sat
// open forever once its one notification went unnoticed — confirmed live
// 2026-07-27 (docs/tasks/backlog-feature-improvement.md): items 4f03de7b and
// 505fb733 sat in "idea" for 2 days, only recovering once a human manually
// re-triggered triage. Mirrors reconcilePushFailedItems' shape exactly
// (Phase B of docs/tasks/backlog-stuck-item-auto-remediation.md).
// Best-effort: query failures are logged, never returned.
func (l *BacklogLifecycleListener) reconcileOrphanedTriageRemediation(ctx context.Context, er *session.EntRepository) {
	open, err := er.FindOpenStuckStates(ctx)
	if err != nil {
		log.Warn("[BacklogLifecycle] reconcileOrphanedTriageRemediation FindOpenStuckStates error", "error", err)
		return
	}
	for _, row := range open {
		if row.Reason != domain.StuckReasonOrphanedTriage {
			continue
		}
		if row.ItemStatus != domain.BacklogStatusIdea && row.ItemStatus != domain.BacklogStatusQueued {
			continue // no longer applicable — selfHealStuck resolves it once the item leaves idea/queued
		}
		// Checked before RemediationDue so a held item does not spend backoff attempts.
		if l.heldByTransitionDenial(ctx, &backlogdto.BacklogItemData{ID: row.ItemID, Status: string(row.ItemStatus)}, "orphaned_triage_remediation") {
			continue
		}
		l.retryOrphanedTriageWithBackoffGate(ctx, row.ItemID, row.ItemTitle)
	}
}

// retryOrphanedTriageWithBackoffGate dispatches TriageRespawner.AutoRespawnTriage
// through the shared remediation backoff gate (Storage.RemediationDue,
// session/backlog_remediation.go) — the "orphaned_triage" reason's remediation
// action per docs/tasks/backlog-stuck-item-auto-remediation.md Phase B.
// Mirrors retryPushFailedWithBackoffGate's shape (bare goroutine, no
// semaphore): AutoRespawnTriage's underlying TriggerTriage call returns
// immediately after creating an ItemSession — the actual headless triage call
// runs inside TriggerTriage's own goroutine — so there is no live LLM call
// here to bound concurrency against, unlike markAbandonedReview's
// reviewSem-gated respawn (TriggerReReview blocks synchronously for the
// review call's duration). Best-effort: gate query/write errors are logged,
// never returned, and fail OPEN (still attempts the retry) rather than
// silently stranding the item — same rationale as
// retryPushFailedWithBackoffGate/remediateStaleWorkWithBackoffGate.
func (l *BacklogLifecycleListener) retryOrphanedTriageWithBackoffGate(ctx context.Context, itemID, itemTitle string) {
	respawner := l.getTriageRespawner()
	if respawner == nil {
		return
	}

	// A fan-out- or cost-ceiling abort is deterministic evidence a retry overruns again
	// (ADR-029): the shared backoff would re-spend up to the ceiling on every
	// attempt and, once parked, on the cold heartbeat forever. Leave it for a human.
	if sessions, sessErr := l.storage.ListItemSessions(ctx, itemID); sessErr == nil {
		if latest := latestTriageSession(sessions); latest != nil && (latest.EndReason == TriageEndReasonFanoutCeiling || latest.EndReason == TriageEndReasonCostCeiling) {
			log.Info("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate: latest triage hit a spend/fan-out ceiling, not auto-retrying", "item", itemID, "endReason", latest.EndReason)
			return
		}
		if n := consecutiveTriageParseErrors(sessions); n >= MaxConsecutiveTriageParseErrors {
			l.skipRetryAfterParseErrors(itemID, itemTitle, n, sessions)
			return
		}
	}

	// A content-unchanged skip is just as deterministic as the ceiling abort
	// above, but unlike that case it costs nothing to retry — AutoRespawnTriage's
	// own unchanged-content gate (server/services' respawnTriage) never reaches
	// the LLM, it's a free, idempotent no-op that posts the real "needs human
	// action" note via recordTriageSkip. So rather than skip the retry outright,
	// call it directly and return WITHOUT ever touching RemediationDue: spending
	// the shared backoff budget on a call that can only ever self-skip would
	// eventually park the row and fire a "use Reset to try again automatically"
	// notification that doesn't name the real blocker and, if followed, would
	// just restart the identical no-op loop (see IsRetriagePointless's doc
	// comment on TriageRespawner for the live items this closes).
	if respawner.IsRetriagePointless(ctx, itemID) {
		go func() {
			if err := respawner.AutoRespawnTriage(l.shutdownCtx, itemID); err != nil {
				log.Warn("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate: pointless-retriage self-skip failed", "item", itemID, "error", err)
			}
		}()
		return
	}

	due, justParked, gateErr := l.storage.RemediationDue(ctx, itemID, domain.StuckReasonOrphanedTriage)
	if gateErr != nil {
		log.Warn("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate RemediationDue failed", "item", itemID, "error", gateErr)
		due = true // fail open — see retryPushFailedWithBackoffGate's identical rationale
	}
	if justParked {
		l.recordTriageParkAndMaybeEscalate(itemID, time.Now())
		l.notify(itemID,
			"Auto-triage paused",
			fmt.Sprintf("%s — automated triage retry has been attempted %d times over an extended period without resolving. It now needs manual attention; use Reset to try again automatically.", itemTitle, session.MaxRemediationAttempts),
			8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			true, true, // urgent, important — automated retry gave up; a genuine dead end
		)
	}
	if !due {
		log.Info("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate: orphaned_triage remediation backoff not yet due, skipping retry", "item", itemID)
		return
	}

	go func() {
		if err := respawner.AutoRespawnTriage(l.shutdownCtx, itemID); err != nil {
			log.Warn("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate AutoRespawnTriage failed", "item", itemID, "error", err)
		}
	}()
}

// skipRetryAfterParseErrors leaves an item whose triage keeps ending in parse_error for a
// human (the output is deterministic evidence a retry repeats it), notifying once per
// latest failing session.
func (l *BacklogLifecycleListener) skipRetryAfterParseErrors(itemID, itemTitle string, n int, sessions []backlogdto.ItemSessionSummary) {
	latest := latestTriageSession(sessions)
	log.Info("[BacklogLifecycle] retryOrphanedTriageWithBackoffGate: consecutive triage parse_error cap reached, not auto-retrying", "item", itemID, "consecutive", n)
	if _, seen := l.parseErrorCapNotified.LoadOrStore(latest.ID, struct{}{}); seen {
		return
	}
	l.notify(itemID,
		"Auto-triage stopped",
		fmt.Sprintf("%s: triage ended with unparseable output %d times in a row, so automatic retries stopped. Trigger triage manually once the cause is fixed.", itemTitle, n),
		8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
		true, true, // urgent, important
	)
}
