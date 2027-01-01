package backlog

import (
	"context"
	"fmt"
	"time"

	"github.com/tstapler/stapler-squad/log"
	"github.com/tstapler/stapler-squad/session"
	"github.com/tstapler/stapler-squad/session/backlog/liveness"
	"github.com/tstapler/stapler-squad/session/backlog/stuck"
	"github.com/tstapler/stapler-squad/session/domain"
	"github.com/tstapler/stapler-squad/session/domain/backlogdto"
	"github.com/tstapler/stapler-squad/session/instance"
)

// StaleWorkRemediator can clean up and respawn an in_progress backlog item
// whose active work session has gone stale (StuckReasonStaleWork — no
// progress reported for over liveness.MaxWorkSessionStaleness) but is NOT a zombie:
// the underlying tmux session and pane process are still alive
// (Instance.TmuxAlive/PaneProcessDead), so the generic tmux health check
// never flags it — the agent inside simply finished its own work and is
// idle at an interactive prompt instead of properly closing out. Before this
// existed, reconcileStaleWorkSessions was detection-only (MarkStuck +
// notify), so such an item sat "in_progress" forever once the agent went
// idle (docs/tasks/backlog-stuck-item-auto-remediation.md Phase B; live
// repro 2026-07-20, item 9264efe7-b4c2-455a-9e2a-ab0196a63ecd, rework suffix
// -r14). Implemented outside this package (BacklogService owns the live
// Instance registry needed to kill the stale tmux pane) and wired via
// SetStaleWorkRemediator, same pattern as AutoReopenSpawner/PRFixSpawner.
type StaleWorkRemediator interface {
	// RemediateStaleWorkSession ends the item's current stale work session
	// (killing its tmux pane but keeping the worktree so uncommitted work
	// survives) and spawns a fresh one with a new turn budget. No-op (nil
	// error) if the item already moved off in_progress or its work session
	// already ended by the time this runs.
	RemediateStaleWorkSession(ctx context.Context, itemID string) error
}

// ReworkBlockStaleResolver re-checks whether a review-status item's open
// StuckReasonReworkBlockedStale row (server/services/backlog_service_triage.go's
// notifyIfActiveWorkSessionStale) should resolve — because the blocking work
// session has produced output again, has ended, or the item has left review —
// and clears the row via storage.ResolveStuck if so. Implemented outside this
// package (BacklogService owns the live SessionStopper needed to re-check
// liveness/staleness) and wired via SetReworkBlockStaleResolver, mirroring
// StaleWorkRemediator/SetStaleWorkRemediator exactly: session-package
// orchestration (reconcileReworkBlockedStaleResolution) needs a
// server/services-layer, liveness-aware action, and this narrow interface —
// not a direct sessionStopper-shaped dependency added to
// BacklogLifecycleListener — is this codebase's established pattern for that.
// No automated remediation counterpart exists for this reason (unlike
// StaleWorkRemediator's RemediateStaleWorkSession) — see
// StuckReasonReworkBlockedStale's doc comment (session/domain/backlog.go) for
// why that's intentional, not a gap.
type ReworkBlockStaleResolver interface {
	// ResolveReworkBlockedStaleIfRecovered no-ops (nil error) if the item
	// still has an open, still-stale blocking work session. Best-effort: a
	// storage error is logged by the caller, never returned to the reconcile
	// tick as a hard failure.
	ResolveReworkBlockedStaleIfRecovered(ctx context.Context, itemID string) error
}

func (l *BacklogLifecycleListener) reconcileStaleWorkSessions(ctx context.Context, er *session.EntRepository) { //nolint:gocognit // moved verbatim by the package split; simplification is a separate change
	items, err := l.storage.ListBacklogItems(ctx, backlogdto.BacklogItemFilter{
		Statuses: []string{string(domain.BacklogStatusInProgress)},
	})
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions list error: %v", err)
		return
	}

	stillStale := make(map[string]bool)

	for _, item := range items {
		sessions, sessErr := l.storage.ListItemSessions(ctx, item.ID)
		if sessErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions ListItemSessions item=%s: %v", item.ID, sessErr)
			continue
		}
		var active *backlogdto.ItemSessionSummary
		for i := range sessions {
			if sessions[i].Role == instance.SessionRoleWork && sessions[i].EndedAt == nil {
				active = &sessions[i]
				break
			}
		}
		if active == nil {
			if l.flagStoppedWork(ctx, er, &item, sessions) {
				stillStale[item.ID] = true
			}
			continue
		}
		lastProgress := active.CreatedAt
		if active.LastProgressAt != nil {
			lastProgress = *active.LastProgressAt
		}

		// Shape B (liveness.LivenessKindHeartbeat), keyed BacklogStatusInProgress — Epic 1.4,
		// Story 1.4.3. Nil-guarded: an unwired/unresolvable engine falls back to the
		// literal liveness.MaxWorkSessionStaleness constant, unchanged from before.
		maxNoProgress := liveness.MaxWorkSessionStaleness
		if l.livenessEngine != nil {
			if def, defErr := l.livenessEngine.LivenessFor(domain.BacklogStatusInProgress, backlogdto.PipelineMode(item.PipelineMode)); defErr == nil && !def.IsNoTimeout() {
				maxNoProgress = def.MaxNoProgressDuration
			}
		}
		if !stuck.StaleWork(lastProgress, time.Now(), maxNoProgress) {
			stillStale[item.ID] = l.flagIfOrphaned(ctx, er, item.ID, active.SessionUUID, lastProgress)
			continue
		}
		stillStale[item.ID] = true

		applied, markErr := er.MarkStuck(ctx, item.ID, domain.StuckReasonStaleWork, domain.BacklogStatusInProgress,
			fmt.Sprintf("no progress since %s", lastProgress))
		if markErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions MarkStuck item=%s: %v", item.ID, markErr)
			continue
		}
		if !applied {
			// Status precondition mismatch (item moved off in_progress between
			// the ListBacklogItems read above and this write) — nothing to mark
			// or remediate this tick.
			continue
		}
		rows, findErr := er.FindOpenStuckStates(ctx)
		if findErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions FindOpenStuckStates item=%s: %v", item.ID, findErr)
			continue
		}
		row, ok := backlogdto.FindOpenStuckStateFor(rows, item.ID, domain.StuckReasonStaleWork)
		if !ok {
			continue
		}
		if row.NotifiedAt != nil {
			// Already notified on a prior tick — not the first sighting.
			// Notify-once semantics already covered the "give it a chance"
			// window on the tick that opened this row; from here on,
			// automated remediation takes over, itself gated by the shared
			// backoff schedule (RemediationDue), independent of the
			// per-item rework cap (docs/tasks/backlog-stuck-item-auto-
			// remediation.md Phase B — a live item with reworkCapOverride=0
			// (unlimited) had bounced through this exact stale-agent-idle
			// shape 14 times with nothing ever unsticking it).
			l.remediateStaleWorkWithBackoffGate(ctx, item.ID, item.Title)
			continue
		}

		log.WarningLog().Printf("[BacklogLifecycle] item %s work session %s stale (no progress since %s)", item.ID, active.SessionUUID, lastProgress)
		l.notify(item.ID,
			"Work session may be stuck",
			fmt.Sprintf("%s — no progress reported in over %s. It may be hung or working silently.", item.Title, maxNoProgress),
			8,            // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			false, false, // urgent, important — routine stuck-poll, not yet a confirmed dead end
		)
		if _, notifyErr := er.MarkStuckNotified(ctx, item.ID, domain.StuckReasonStaleWork); notifyErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions MarkStuckNotified item=%s: %v", item.ID, notifyErr)
		}
		// AC4-shaped on_session_stale callback (webhook-triggers Phase 5): fired
		// exactly once per crossing, reusing MarkStuckNotified's own dedup above
		// (this branch is only reached on the first sighting — row.NotifiedAt was
		// nil) rather than adding a second, separate "have we fired" flag.
		er.DispatchCallback("session_stale", map[string]any{
			"event":       "session_stale",
			"item_id":     item.ID,
			"title":       item.Title,
			"session_id":  active.SessionUUID,
			"occurred_at": time.Now(),
		})
	}

	// Poll-shaped resolve (else-branch, pre-mortem F2): an in_progress item
	// with an open stale_work row whose session resumed reporting progress
	// must be resolved here — same-status clears are invisible to the
	// status-anchored self-heal sweep.
	open, openErr := er.FindOpenStuckStates(ctx)
	if openErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions FindOpenStuckStates(resolve pass) error: %v", openErr)
		return
	}
	for _, row := range open {
		if row.Reason != domain.StuckReasonStaleWork {
			continue
		}
		if row.ItemStatus != domain.BacklogStatusInProgress {
			continue // self-heal sweep handles it once status has moved on
		}
		if stillStale[row.ItemID] {
			continue // still stale this tick
		}
		l.resolveStuckLogged(ctx, er, row.ItemID, domain.StuckReasonStaleWork, "reconcileStaleWorkSessions")
	}
}

// flagIfOrphaned opens a stale_work row for an orphaned session. Report only: notification and
// remediation wait for the full no-progress threshold.
func (l *BacklogLifecycleListener) flagIfOrphaned(ctx context.Context, er *session.EntRepository, itemID, sessionUUID string, lastProgress time.Time) bool {
	silentSince, orphaned := l.orphanedSince(ctx, er, itemID, sessionUUID, lastProgress)
	if !orphaned {
		return false
	}
	if _, err := er.MarkStuck(ctx, itemID, domain.StuckReasonStaleWork, domain.BacklogStatusInProgress,
		fmt.Sprintf("no session driver and no progress since %s", silentSince)); err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileStaleWorkSessions MarkStuck orphan item=%s: %v", itemID, err)
	}
	return true
}

// orphanedSince reports whether a work session has no driver and has been silent, in output and
// reported progress, past liveness.MaxOrphanedWorkSessionSilence, and is not waiting on a reply.
func (l *BacklogLifecycleListener) orphanedSince(ctx context.Context, er *session.EntRepository, itemID, sessionUUID string, lastProgress time.Time) (time.Time, bool) {
	probe := l.getDriverlessProbe()
	if probe == nil {
		return time.Time{}, false
	}
	lastOutput, driverless := probe(sessionUUID)
	if !driverless {
		return time.Time{}, false
	}
	if lastOutput.After(lastProgress) {
		lastProgress = lastOutput
	}
	if !stuck.StaleWork(lastProgress, time.Now(), liveness.MaxOrphanedWorkSessionSilence) {
		return time.Time{}, false
	}
	if waitingOnReply(ctx, er, itemID, sessionUUID) {
		return time.Time{}, false
	}
	return lastProgress, true
}

// waitingOnReply reports whether a scheduled wake will prompt the session, or a question it
// asked, or one naming it, is unanswered. A lookup error counts as waiting.
func waitingOnReply(ctx context.Context, er *session.EntRepository, itemID, sessionUUID string) bool {
	wakes, err := er.ListWakeTriggersByOwner(ctx, sessionUUID, domain.WakeStatusPending, domain.WakeStatusClaimed, domain.WakeStatusNeedsRevive)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] waitingOnReply wakes session=%s: %v", sessionUUID, err)
		return true
	}
	if len(wakes) > 0 {
		return true
	}
	questions, err := openQuestions(ctx, er, itemID, sessionUUID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] waitingOnReply questions session=%s: %v", sessionUUID, err)
		return true
	}
	return questions > 0
}

// openQuestions also matches rows that name the session without an asker, as the RPC writes
// them. Other questions on the item never expire while it is open, so they do not count.
func openQuestions(ctx context.Context, er *session.EntRepository, itemID, sessionUUID string) (int, error) {
	asked, err := er.ListOpenGuidanceRequestsByAsker(ctx, sessionUUID)
	if err != nil {
		return 0, err
	}
	_, onSession, _, err := er.ListPendingGuidanceRequests(ctx, domain.RequestScopeSession, sessionUUID, 0)
	if err != nil {
		return 0, err
	}
	onItem, _, _, err := er.ListPendingGuidanceRequests(ctx, domain.RequestScopeBacklogItem, itemID, 0)
	if err != nil {
		return 0, err
	}
	named := 0
	for _, q := range onItem {
		if q.SessionUUID == sessionUUID {
			named++
		}
	}
	return len(asked) + onSession + named, nil
}

// WorkSessionAwaitsAgent reports whether the agent in sessionUUID has work to get on with: it is
// a work session, not deliberately stopped, of an in_progress item that is neither parked for a
// person nor waiting on a reply.
func WorkSessionAwaitsAgent(ctx context.Context, storage *session.Storage, sessionUUID string) bool {
	is, err := storage.GetItemSessionBySessionUUID(ctx, sessionUUID)
	if err != nil || is.Role != instance.SessionRoleWork {
		return false
	}
	if is.EndedAt != nil && (is.EndReason == domain.EndReasonKilled || !domain.IsExitDerivedEndReason(is.EndReason)) {
		return false
	}
	item, err := storage.GetBacklogItem(ctx, is.BacklogItemID)
	if err != nil || item.Status != string(domain.BacklogStatusInProgress) {
		return false
	}
	return !parkedForPerson(ctx, storage, item) && !waitingOnReply(ctx, storage.Repo, item.ID, sessionUUID)
}

// parkedForPerson reports whether an open stuck row holds item on purpose, so that nothing may
// prompt its session. A lookup error counts as parked.
func parkedForPerson(ctx context.Context, storage *session.Storage, item *backlogdto.BacklogItemData) bool {
	// Not FindOpenStuckStates: snoozing a parked row must not un-park the item.
	rows, err := storage.ListStuckStatesForItem(ctx, item.ID)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] parkedForPerson item=%s: %v", item.ID, err)
		return true
	}
	for _, row := range rows {
		if row.ResolvedAt != nil {
			continue
		}
		switch row.Reason {
		case domain.StuckReasonRepeatedLoop, domain.StuckReasonRepeatedNoopDispatch, domain.StuckReasonReworkCap,
			domain.StuckReasonBounceCapExhausted, domain.StuckReasonOversizedScope, domain.StuckReasonBlockedByEpicEscalation:
			return true
		case domain.StuckReasonAutonomousStuck:
			if row.RemediationAttempts >= session.MaxRemediationAttempts {
				return true
			}
		}
	}
	denied, err := storage.HasOpenTransitionDenied(ctx, item.ID, domain.BacklogStatus(item.Status))
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] parkedForPerson denial item=%s: %v", item.ID, err)
		return true
	}
	return denied
}

// stoppedWorkGrace covers remediation's window between ending a session and respawning.
const stoppedWorkGrace = 5 * time.Minute

// workWasStopped reports whether nothing is open and the newest work session was killed.
func workWasStopped(sessions []backlogdto.ItemSessionSummary, now time.Time) bool {
	var newest *backlogdto.ItemSessionSummary
	for i := range sessions {
		if sessions[i].EndedAt == nil {
			return false
		}
		if sessions[i].Role == instance.SessionRoleWork && (newest == nil || sessions[i].CreatedAt.After(newest.CreatedAt)) {
			newest = &sessions[i]
		}
	}
	return newest != nil && newest.EndReason == domain.EndReasonKilled && now.Sub(*newest.EndedAt) > stoppedWorkGrace
}

// flagStoppedWork surfaces an in_progress item whose work was stopped, once. It never
// respawns: the stop was deliberate. It reports whether an open row must be kept.
func (l *BacklogLifecycleListener) flagStoppedWork(ctx context.Context, er *session.EntRepository, item *backlogdto.BacklogItemData, sessions []backlogdto.ItemSessionSummary) bool {
	if !workWasStopped(sessions, time.Now()) {
		return false
	}
	// A re-claim moves the item to in_progress before its new session row exists.
	claimed, ok, err := er.GetMostRecentStatusEventAt(ctx, item.ID, domain.BacklogStatusInProgress)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] flagStoppedWork status event item=%s: %v", item.ID, err)
		return true // unknown: keep an open row so the next tick does not notify again
	}
	if ok && time.Since(claimed) <= stoppedWorkGrace {
		return false
	}
	applied, err := er.MarkStuck(ctx, item.ID, domain.StuckReasonStaleWork, domain.BacklogStatusInProgress,
		"work session was stopped; nothing is working on this item")
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] flagStoppedWork MarkStuck item=%s: %v", item.ID, err)
	}
	if !applied {
		return true
	}
	// MarkStuckNotified reports true only for the call that set notified_at.
	first, err := er.MarkStuckNotified(ctx, item.ID, domain.StuckReasonStaleWork)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] flagStoppedWork MarkStuckNotified item=%s: %v", item.ID, err)
	}
	if first {
		l.notify(item.ID,
			"Work session was stopped",
			fmt.Sprintf("%s — its work session was stopped and the item is still in progress. Start it again or move it.", item.Title),
			8,           // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			false, true, // important: the item holds an in-progress slot until someone acts
		)
	}
	return true
}

// reconcileReworkBlockedStaleResolution is the resolve-only counterpart to
// notifyIfActiveWorkSessionStale (server/services/backlog_service_triage.go),
// which marks StuckReasonReworkBlockedStale but has no periodic tick of its
// own to notice when the blocking session recovers, ends, or the item leaves
// review — MarkStuck only ever runs again from inside
// AutoReopenAfterFailedReview, which won't re-fire while the item sits
// untouched in review. Mirrors reconcileStaleWorkSessions' resolve half
// (FindOpenStuckStates -> filter-by-reason -> delegate), but contains no
// liveness-checking logic itself — that's ReworkBlockStaleResolver's job,
// implemented by BacklogService (server/services/backlog_service_triage.go's
// ResolveReworkBlockedStaleIfRecovered), which has the SessionStopper this
// package deliberately does not depend on directly (see
// ReworkBlockStaleResolver's doc comment). Best-effort: query/delegate errors
// are logged, never returned — one item's failure must not skip the rest.
func (l *BacklogLifecycleListener) reconcileReworkBlockedStaleResolution(ctx context.Context, er *session.EntRepository) {
	resolver := l.getReworkBlockStaleResolver()
	if resolver == nil {
		return
	}
	open, openErr := er.FindOpenStuckStates(ctx)
	if openErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileReworkBlockedStaleResolution FindOpenStuckStates error: %v", openErr)
		return
	}
	for _, row := range open {
		if row.Reason != domain.StuckReasonReworkBlockedStale {
			continue
		}
		if resolveErr := resolver.ResolveReworkBlockedStaleIfRecovered(ctx, row.ItemID); resolveErr != nil {
			log.WarningLog().Printf("[BacklogLifecycle] reconcileReworkBlockedStaleResolution ResolveReworkBlockedStaleIfRecovered item=%s: %v", row.ItemID, resolveErr)
		}
	}
}

// reconcileBlockedByDependencyResolution is the resolve-only counterpart to
// notifyBlockedByDependency (server/services/backlog_service_triage.go),
// which marks StuckReasonBlockedByDependency but only runs from inside
// DequeueNextQueuedItems's claim-error path — an item that's already been
// skipped once this sweep won't be re-examined until the next sweep, and if
// nothing else ever queues past it, the stuck row would otherwise sit open
// forever even after every blocker reaches done/archived (AC2). Mirrors
// reconcileReworkBlockedStaleResolution's shape (FindOpenStuckStates ->
// filter-by-reason -> re-check -> resolveStuckLogged), but re-checks the
// blocking condition directly via UnresolvedBlockerItemIDs rather than
// delegating to an external resolver, since dependency resolution is pure
// storage state with no session liveness to consult. Best-effort:
// query failures are logged, never returned — one item's failure must not
// skip the rest.
func (l *BacklogLifecycleListener) reconcileBlockedByDependencyResolution(ctx context.Context, er *session.EntRepository) {
	open, openErr := er.FindOpenStuckStates(ctx)
	if openErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileBlockedByDependencyResolution FindOpenStuckStates error: %v", openErr)
		return
	}

	itemIDs := make([]string, 0, len(open))
	for _, row := range open {
		if row.Reason == domain.StuckReasonBlockedByDependency {
			itemIDs = append(itemIDs, row.ItemID)
		}
	}
	if len(itemIDs) == 0 {
		return
	}

	stillBlocked, err := er.UnresolvedBlockerItemIDs(ctx, itemIDs)
	if err != nil {
		log.WarningLog().Printf("[BacklogLifecycle] reconcileBlockedByDependencyResolution UnresolvedBlockerItemIDs error: %v", err)
		return
	}

	for _, itemID := range itemIDs {
		if stillBlocked[itemID] {
			continue
		}
		l.resolveStuckLogged(ctx, er, itemID, domain.StuckReasonBlockedByDependency, "reconcileBlockedByDependencyResolution")
	}
}

// DispatchHolder is optionally implemented by a remediator that can tell that an item may not be
// started now (an epic hold). The gates then spend no remediation attempt on it.
type DispatchHolder interface {
	DispatchHeld(ctx context.Context, itemID string) bool
}

func dispatchHeld(ctx context.Context, remediator any, itemID string) bool {
	holder, ok := remediator.(DispatchHolder)
	return ok && holder.DispatchHeld(ctx, itemID)
}

// ReviewReopenHolder is the review-reopen gate's variant of DispatchHolder: some held items
// (a failed epic integration check) must still reach the reopener.
type ReviewReopenHolder interface {
	ReviewReopenHeld(ctx context.Context, itemID string) bool
}

func reviewReopenHeld(ctx context.Context, reopener any, itemID string) bool {
	if holder, ok := reopener.(ReviewReopenHolder); ok {
		return holder.ReviewReopenHeld(ctx, itemID)
	}
	return dispatchHeld(ctx, reopener, itemID)
}

// remediateStaleWorkWithBackoffGate dispatches StaleWorkRemediator.
// RemediateStaleWorkSession through the shared remediation backoff gate
// (Storage.RemediationDue, session/backlog_remediation.go) — the
// "stale_work" reason's remediation action per
// docs/tasks/backlog-stuck-item-auto-remediation.md Phase B. Mirrors
// retryPushFailedWithBackoffGate's shape (bare goroutine, no semaphore — see
// that function's doc comment for why the reviewSem review-gate respawns
// share is not needed here either: ending a stale ItemSession and
// respawning a fresh one is fast compared to a live headless LLM call).
// Best-effort: gate query/write errors are logged, never returned, and fail
// OPEN (still attempts the remediation) rather than silently stranding the
// item — same rationale as autoReopenWithBackoffGate/
// retryPushFailedWithBackoffGate.
//
// Deliberately does NOT add a second liveness check before dispatching
// (e.g. re-querying Instance.TmuxAlive/PaneProcessDead here) — the caller
// (reconcileStaleWorkSessions) already reconfirmed stuck.StaleWork() true this
// tick, and RemediationDue's own backoff (minimum 30 minutes after the
// first notification) has independently elapsed by the time due=true. A
// second, independently-computed liveness heuristic here could disagree
// with that detector and cause flapping; trust the one signal already
// gating this call.
func (l *BacklogLifecycleListener) remediateStaleWorkWithBackoffGate(ctx context.Context, itemID, itemTitle string) {
	remediator := l.getStaleWorkRemediator()
	if remediator == nil || dispatchHeld(ctx, remediator, itemID) {
		return
	}

	due, justParked, gateErr := l.storage.RemediationDue(ctx, itemID, domain.StuckReasonStaleWork)
	if gateErr != nil {
		log.WarningLog().Printf("[BacklogLifecycle] remediateStaleWorkWithBackoffGate RemediationDue item=%s: %v", itemID, gateErr)
		due = true // fail open — see retryPushFailedWithBackoffGate's identical rationale
	}
	if justParked {
		l.notify(itemID,
			"Auto-rework paused",
			fmt.Sprintf("%s — automated stale-session recovery has been retried %d times over an extended period without resolving. It now needs manual attention; use Reset to try again automatically.", itemTitle, session.MaxRemediationAttempts),
			8,          // sessionv1.NotificationType_NOTIFICATION_TYPE_WARNING
			true, true, // urgent, important — automated recovery gave up; a genuine dead end needing manual review
		)
	}
	if !due {
		log.InfoLog().Printf("[BacklogLifecycle] remediateStaleWorkWithBackoffGate item=%s: stale_work remediation backoff not yet due, skipping", itemID)
		return
	}

	go func() {
		if err := remediator.RemediateStaleWorkSession(l.shutdownCtx, itemID); err != nil {
			log.ErrorLog().Printf("[BacklogLifecycle] remediateStaleWorkWithBackoffGate RemediateStaleWorkSession item=%s: %v", itemID, err)
		}
	}()
}
