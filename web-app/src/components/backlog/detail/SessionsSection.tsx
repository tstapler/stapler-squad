"use client";
// +feature: backlog:session-steer

import { useEffect, useRef, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import type { BacklogItem, LinkedSession, PipelineMode } from "@/lib/hooks/useBacklogService";
import { CollapsibleSection, CollapsibleGroup } from "@/components/ui/Collapsible";
import { useAnalytics } from "@/lib/analytics";
import { classifySessionKind, isSteerable, DIAGNOSE_SESSION_PANEL_FLAG, type SessionKind } from "@/lib/backlog/sessionKind";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { resolvePipelineModeDisplay, resolveExecutorProvenance } from "@/lib/backlog/pipelineModeDisplay";
import { formatDate } from "@/lib/backlog/formatDate";
import { useShowMore } from "@/lib/hooks/useShowMore";
import { getErrorMessage } from "@/lib/utils/connectError";
import { SessionMonitor } from "../SessionMonitor";
import { SessionDiagnosticPanel } from "./SessionDiagnosticPanel";
import { DiagnoseSessionPanel } from "./DiagnoseSessionPanel";
import { JumpToSessionPanel } from "./JumpToSessionPanel";
import { JulesStatusBadge, type JulesSessionPhase } from "../JulesStatusBadge";
import * as styles from "../BacklogItemDetail.css";
import * as sectionStyles from "./SessionsSection.css";

// Jules end reasons that represent a successful outcome (session/jules_session_poller.go's
// applyCompletedState) -- everything else ("jules_failed", "jules_session_missing",
// "jules_timed_out", "dispatch_incomplete") is a failure. Kept local to this file
// since ItemSession carries no dedicated Jules-outcome field, only the generic
// end_reason string already used for headless triage/review buckets.
const JULES_SUCCESS_END_REASONS = new Set(["jules_completed", "jules_completed_no_pr"]);

/**
 * Computes a jules_work row's badge phase from fields already on the wire
 * (role/endedAt/endReason) -- there is no live Jules API state on
 * ItemSession itself, only the coarse durable outcome (Story 3.3.2, Task
 * 3.3.2a). An open row is always "running": SessionsSection has no signal to
 * distinguish Queued/Planning/AwaitingPlanApproval, all of which the poller
 * treats identically (session/jules_session_poller.go's applyNonTerminalState).
 * authReconnectRequired overrides every open row account-wide (ux.md §4.2
 * step 6/plan.md Story 2.3.4) -- a closed row's phase is never overridden.
 */
function computeJulesPhase(session: LinkedSession, authReconnectRequired: boolean): JulesSessionPhase {
  if (!session.endedAt) {
    return authReconnectRequired ? "reconnect-required" : "running";
  }
  return JULES_SUCCESS_END_REASONS.has(session.endReason ?? "") ? "done" : "failed";
}

// Jules doesn't persist a web URL on ItemSession (only the ephemeral API
// response carries s.URL, session/jules_session_poller.go's
// julesSessionWebURL) -- the durable session_uuid is stored as
// "jules-sessions/<id>" (julesSessionNameFromUUID's inverse), which maps
// onto the same "https://jules.google.com/session/<id>" shape the backend's
// own failure notes already link to (plan.md:894).
const JULES_SESSION_UUID_PREFIX = "jules-sessions/";

function julesWebUrlFor(session: LinkedSession): string {
  const id = session.sessionId.startsWith(JULES_SESSION_UUID_PREFIX)
    ? session.sessionId.slice(JULES_SESSION_UUID_PREFIX.length)
    : session.sessionId;
  return `https://jules.google.com/session/${id}`;
}

// Partial (not a full Record<SessionKind, ...>) because "work"/"review" are
// Real Sessions rendered via the plain <a> branch below and never look this
// map up — only the 3 Synthetic Session kinds need an icon here.
const SYNTHETIC_KIND_ICON: Partial<Record<SessionKind, string>> = {
  headless_diagnostic: "🩺",
  diagnose: "🩺",
  blocked_guardrail: "🚫",
  manual_review_marker: "✍️",
};

function firstLine(message: string): string {
  const newlineIndex = message.indexOf("\n");
  return newlineIndex === -1 ? message : message.slice(0, newlineIndex);
}

export interface SessionsSectionProps {
  item: BacklogItem;
  pipelineModes: PipelineMode[];
  latestWorkSession: LinkedSession | undefined;
  deletingSessionId: string | null;
  defaultExpanded: boolean;
  onDeleteSession: (session: LinkedSession) => void;
  /**
   * Steers a live work/review session via the widened UpdateSession RPC
   * (Epic 2.1). Rejects on failure so the inline composer (Task 2.2.2c) can
   * keep itself open and surface the error instead of closing optimistically.
   */
  onSteerSession: (session: LinkedSession, message: string) => Promise<void>;
  steeringSessionId: string | null;
  /**
   * GetJulesConfig's account-wide auth_reconnect_required flag (Story
   * 2.3.4) -- overrides every open jules_work row's badge to
   * "reconnect-required" regardless of its own computed phase. Defaults to
   * false so every other call site (and every pre-existing test) is
   * unaffected.
   */
  authReconnectRequired?: boolean;
  /**
   * Fetches the full Session proto by id, for JumpToSessionPanel's real
   * inline terminal. Optional (defaults to a no-op) so the many existing
   * SessionsSection unit tests that predate this prop don't all need
   * updating just to satisfy the type — the real caller (BacklogItemDetail)
   * always supplies useSessionService's getSession.
   */
  getSession?: (id: string) => Promise<Session | null>;
  /** Passed through to JumpToSessionPanel's "Session not found." state (pr_pending items). */
  onRestartWork?: () => void;
}

const SHOW_MORE_CAP = 5;

/**
 * Linked-sessions list, total cost, and the active-session monitor —
 * extracted verbatim from BacklogItemDetail.tsx (Story 3.1.4, Task 3.1.4c).
 * Default-expanded (primary operational info, per requirements' emphasis
 * on session inspectability). Caps its default rendering to the 5 most
 * recent sessions via `useShowMore` (Task 3.1.4c2, Blocker C fix) — a
 * single already-expanded section could otherwise reproduce the
 * "everything visible, nothing prioritized" problem this project exists
 * to fix, one level down, for heavily-cycled items.
 */
export function SessionsSection({
  item,
  pipelineModes,
  latestWorkSession,
  deletingSessionId,
  defaultExpanded,
  onDeleteSession,
  onSteerSession,
  steeringSessionId,
  authReconnectRequired = false,
  getSession = async () => null,
  onRestartWork,
}: SessionsSectionProps) {
  const { track } = useAnalytics();
  const diagnosePanelEnabled = useFeatureFlag(DIAGNOSE_SESSION_PANEL_FLAG);
  const { visible, hasMore, remaining, showAll } = useShowMore(
    item.id,
    "sessions",
    item.linkedSessions,
    SHOW_MORE_CAP
  );

  // Steer composer state (Story 2.2.2). Mirrors TriageDiffSection's
  // openIndex/draft/toggleRefs shape (Gap 1's same inline-disclosure
  // pattern) — keyed by sessionId rather than array index since sessions
  // aren't positionally stable across a "show more" expansion.
  //
  // steerDrafts is keyed per-sessionId (Record<string, string>), not a
  // single shared string — matching TriageDiffSection's answerDrafts
  // (Record<number, string>) for the same "multiple independent inline
  // forms" problem. A single shared draft let an unsent draft typed for
  // session A survive into session B's composer when the operator switched
  // Steer targets without sending, risking the draft being sent to the
  // wrong session (code review finding, PR #457).
  const [openSteerFor, setOpenSteerFor] = useState<string | null>(null);
  const [steerDrafts, setSteerDrafts] = useState<Record<string, string>>({});
  const [steerError, setSteerError] = useState<string | null>(null);
  const steerToggleRefs = useRef<Record<string, HTMLButtonElement | null>>({});
  const steerInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (openSteerFor !== null) {
      steerInputRef.current?.focus();
    }
  }, [openSteerFor]);

  const clearSteerDraft = (sessionId: string) => {
    setSteerDrafts((prev) => {
      if (!(sessionId in prev)) return prev;
      const next = { ...prev };
      delete next[sessionId];
      return next;
    });
  };

  const handleSteerCancel = () => {
    const sessionId = openSteerFor;
    const toggle = sessionId ? steerToggleRefs.current[sessionId] : null;
    setOpenSteerFor(null);
    if (sessionId) clearSteerDraft(sessionId);
    setSteerError(null);
    toggle?.focus();
  };

  const handleSteerSubmit = async (s: LinkedSession) => {
    const message = (steerDrafts[s.sessionId] ?? "").trim();
    if (!message) return;
    // Belt-and-suspenders re-check (pre-mortem failure #2, P2): the Send
    // button's disabled state already re-derives isSteerable(s) live on
    // every render, but a stale click event could still slip through if the
    // session ended between render and click — don't make the network call.
    if (!isSteerable(s)) {
      setSteerError("Session has ended — steering is unavailable.");
      return;
    }
    setSteerError(null);
    try {
      await onSteerSession(s, message);
      track({
        name: "backlog_steer_session",
        category: "user_action",
        component: "SessionsSection",
        labels: { role: s.role },
      });
      clearSteerDraft(s.sessionId);
      setOpenSteerFor(null);
      steerToggleRefs.current[s.sessionId]?.focus();
    } catch (err) {
      // Keep the composer open and surface the error inline — don't close
      // optimistically on a failed RPC call.
      setSteerError(getErrorMessage(err, "Failed to steer session."));
    }
  };

  // AC0 fix: previously `return null` here, which made a genuinely
  // zero-session item and a live populated→empty transition (blanked-out
  // event data, see WatchBacklogItems root cause) both look like the whole
  // "Sessions" block vanished — indistinguishable from a UI bug. An explicit
  // empty state (matching BacklogEmptyState.tsx's FooterNudge pattern) makes
  // "no sessions" a legible, intentional state instead.
  if (item.linkedSessions.length === 0) {
    return (
      <CollapsibleSection
        sectionKey="sessions"
        title="Sessions (0)"
        defaultExpanded={defaultExpanded}
      >
        <div role="status" aria-live="polite" className={sectionStyles.emptyState}>
          No sessions yet for this item.
        </div>
      </CollapsibleSection>
    );
  }

  const statusToRole: Record<string, string> = {
    idea: "triage",
    in_progress: "work",
    review: "review",
  };
  const expectedRole = statusToRole[item.status];
  // For the "work" role, source from the same current-work-session value as
  // every other call site (Story 1.1.2, D3) instead of re-scanning
  // independently; other roles keep their own lookup since "current work
  // session" isn't what they're asking for.
  const active =
    expectedRole === "work"
      ? latestWorkSession && !latestWorkSession.endedAt
        ? latestWorkSession
        : undefined
      : [...item.linkedSessions]
          .reverse()
          .find(
            (s) =>
              !s.endedAt &&
              s.role === expectedRole &&
              (classifySessionKind(s) === "work" || classifySessionKind(s) === "review")
          );

  return (
    <CollapsibleSection
      sectionKey="sessions"
      title={`Sessions (${item.linkedSessions.length})`}
      defaultExpanded={defaultExpanded}
    >
      <div className={styles.section}>
        <JumpToSessionPanel
          linkedSessions={item.linkedSessions}
          backlogItemId={item.id}
          getSession={getSession}
          onRestartWork={onRestartWork}
        />
        {/* Story 4.1.4: synthetic-session rows (Collapsible + SessionDiagnosticPanel)
            get their own local CollapsibleGroup, deliberately NOT the page-level
            CollapsibleGroup BacklogItemDetail.tsx wraps every top-level sibling
            section in (Task 3.1.4i). SessionsSection's own "sessions"
            CollapsibleSection is a controlled Accordion.Item in that outer group
            (value/onValueChange driven by BacklogItemDetail's sectionExpandEntries,
            which only knows about the fixed top-level section-key set) — nesting
            per-row Items directly into that same shared Accordion.Root would (a)
            immediately be forced closed again by the outer group's controlled
            `value` prop, since a row's sectionKey is never a member of that fixed
            set, and (b) merge dozens of ephemeral row headers into the page-level
            Home/End/Arrow nav loop ADR-027 scoped to top-level siblings only. A
            fresh, uncontrolled CollapsibleGroup here mounts its own Accordion.Root,
            isolating the rows' open/closed state and giving them their own
            row-to-row keyboard nav without disturbing the outer group. */}
        <CollapsibleGroup>
          <div className={styles.sessionList} role="list" aria-label="Linked sessions">
            {visible.map((s) => {
              // A session without endedAt that isn't in the active phase for
              // this item's current status is a stale/orphaned record — label
              // it ended.
              const isOrphan = !s.endedAt && s.role !== statusToRole[item.status];
              const pipelineDisplay = resolvePipelineModeDisplay(s, pipelineModes);
              // Story 5.2.4: the currently-fetched mode this session's frozen
              // snapshot resolves to (or undefined for the default mode / an
              // unrecognized slug) — resolveExecutorProvenance only computes
              // drift when a live mode match exists, mirroring
              // resolvePipelineModeDisplay's own precedent.
              const matchedMode = pipelineModes.find((m) => m.slug === (s.pipelineModeSnapshot ?? ""));
              const provenance = resolveExecutorProvenance(s, matchedMode);
              const kind = classifySessionKind(s);
              // Flag off: a diagnose row keeps its pre-flag plain-link rendering.
              const isDiagnosePanel = kind === "diagnose" && diagnosePanelEnabled;
              const isSynthetic = isDiagnosePanel || (kind !== "work" && kind !== "review" && kind !== "diagnose");
              // A Jules cloud session has no PTY/tmux Instance behind it --
              // never Steerable, never Instance-backed -- so it's routed to
              // its own row content (badge instead of branch chip, no
              // SessionMonitor) ahead of the synthetic/work-review split
              // above, which doesn't know about this kind (Story 3.3.2,
              // Task 3.3.2a).
              const isJulesWork = s.role === "jules_work";
              return (
                <div key={s.entityId ?? s.sessionId} className={styles.sessionRow} role="listitem">
                  <div className={styles.sessionRowMain}>
                    {isJulesWork ? (
                      <div className={sectionStyles.julesRowContent}>
                        <JulesStatusBadge
                          phase={computeJulesPhase(s, authReconnectRequired)}
                          julesWebUrl={julesWebUrlFor(s)}
                        />
                        <div className={sectionStyles.julesRowMeta}>
                          <span className={styles.sessionId} title={s.sessionId}>
                            {s.sessionId}
                          </span>
                          {s.startedAt && <span className={styles.sessionDate}>{formatDate(s.startedAt)}</span>}
                          {s.estimatedCostUsd > 0 && (
                            <span className={styles.sessionCost} title="Estimated session cost">
                              ${s.estimatedCostUsd.toFixed(4)}
                            </span>
                          )}
                        </div>
                      </div>
                    ) : isSynthetic ? (
                      <div className={sectionStyles.diagnosticRowWrapper}>
                        <CollapsibleSection
                          sectionKey={`session-${s.entityId ?? s.sessionId}`}
                          defaultExpanded={false}
                          title={
                            <span className={sectionStyles.diagnosticRowTitle}>
                              <span aria-hidden="true">{SYNTHETIC_KIND_ICON[kind] ?? "🔍"}</span>
                              <span className={styles.sessionId} title={s.sessionId}>
                                {s.sessionId}
                              </span>
                              <span className={styles.sessionRole}>{s.role}</span>
                              {s.startedAt && (
                                <span className={styles.sessionDate}>{formatDate(s.startedAt)}</span>
                              )}
                              {s.estimatedCostUsd > 0 && (
                                <span className={styles.sessionCost} title="Estimated session cost">
                                  ${s.estimatedCostUsd.toFixed(4)}
                                </span>
                              )}
                            </span>
                          }
                        >
                          {isDiagnosePanel ? (
                            <DiagnoseSessionPanel session={s} item={item} />
                          ) : (
                            <SessionDiagnosticPanel session={s} item={item} />
                          )}
                        </CollapsibleSection>
                      </div>
                    ) : (
                      <a className={styles.sessionLink} href={`/?session=${s.sessionId}`} title="Open in terminal">
                        <span className={styles.sessionId} title={s.sessionId}>
                          {s.sessionId}
                        </span>
                        <span className={styles.sessionRole}>{s.role}</span>
                        {s.worktreeBranch && (
                          <span className={styles.branchBadge} title="Git branch for this work session">
                            {s.worktreeBranch}
                          </span>
                        )}
                        {s.baseCommitSha && (
                          <span className={styles.branchBadge} title={`Branched from ${s.baseCommitSha}`}>
                            from {s.baseCommitSha.slice(0, 7)}
                          </span>
                        )}
                        {s.startedAt && <span className={styles.sessionDate}>{formatDate(s.startedAt)}</span>}
                        {s.estimatedCostUsd > 0 && (
                          <span className={styles.sessionCost} title="Estimated session cost">
                            ${s.estimatedCostUsd.toFixed(4)}
                          </span>
                        )}
                        {isOrphan && <span className={styles.sessionEndedBadge}>ended</span>}
                      </a>
                    )}
                    {/* Steer control (Story 2.2.2, ADR-002): never rendered for a
                        synthetic row (headless triage/review, blocked-guardrail,
                        manual-review-marker) — those rows are already a collapsed
                        diagnostic panel, not an action surface. For an ended
                        work/review row it renders disabled+reason instead of being
                        absent, since "this used to be steerable" is real state
                        information. Also never rendered for a jules_work row
                        (Story 3.3.2) — there is no PTY behind a Jules cloud
                        session to steer; classifySessionKind falls back to
                        "work" for this role since it predates Jules, so this
                        guard is explicit rather than relying on isSynthetic. */}
                    {!isSynthetic && !isJulesWork && (
                      // Opens the composer disclosure, not the steer action itself —
                      // the real action is tracked where handleSteerSubmit calls track().
                      // analytics-exempt
                      <button
                        type="button"
                        ref={(el) => {
                          steerToggleRefs.current[s.sessionId] = el;
                        }}
                        className={sectionStyles.sessionSteerBtn}
                        disabled={!isSteerable(s) || steeringSessionId === s.sessionId}
                        aria-disabled={!isSteerable(s)}
                        aria-expanded={openSteerFor === s.sessionId}
                        aria-controls={`session-steer-composer-${s.sessionId}`}
                        title={!isSteerable(s) && s.endedAt ? "Session has ended — steering is unavailable" : undefined}
                        aria-label={`Steer session ${s.sessionId}`}
                        data-testid={`session-steer-toggle-${s.sessionId}`}
                        onClick={(e) => {
                          e.preventDefault();
                          setSteerError(null);
                          setOpenSteerFor(s.sessionId);
                        }}
                      >
                        Steer
                      </button>
                    )}
                    <button
                      className={styles.sessionDeleteBtn}
                      disabled={deletingSessionId === s.sessionId}
                      aria-label="Delete session"
                      onClick={(e) => {
                        e.preventDefault();
                        onDeleteSession(s);
                      }}
                    >
                      {/* The actual delete is tracked by the caller (handleDeleteSession
                          in BacklogItemDetail.tsx already calls track()). */}
                      {/* analytics-exempt */}
                      {deletingSessionId === s.sessionId ? "…" : "Delete"}
                    </button>
                  </div>
                  {!isSynthetic && !isJulesWork && openSteerFor === s.sessionId && (
                    <div
                      id={`session-steer-composer-${s.sessionId}`}
                      data-testid={`session-steer-composer-${s.sessionId}`}
                      className={sectionStyles.steerComposer}
                      role="form"
                      aria-label={`Steer session ${s.sessionId}`}
                    >
                      <input
                        ref={steerInputRef}
                        type="text"
                        className={sectionStyles.steerInput}
                        value={steerDrafts[s.sessionId] ?? ""}
                        onChange={(e) =>
                          setSteerDrafts((prev) => ({ ...prev, [s.sessionId]: e.target.value }))
                        }
                        onKeyDown={(e) => {
                          if (e.key === "Enter") void handleSteerSubmit(s);
                          if (e.key === "Escape") handleSteerCancel();
                        }}
                        placeholder="Steering message…"
                        data-testid={`session-steer-input-${s.sessionId}`}
                        disabled={steeringSessionId === s.sessionId}
                      />
                      <button
                        type="button"
                        className={sectionStyles.steerSubmitButton}
                        onClick={() => void handleSteerSubmit(s)}
                        // Re-derives isSteerable(s) from the current s prop on every
                        // render rather than closing over the value from when the
                        // composer was opened — a session that ends while the
                        // composer is open must disable Send without requiring
                        // close/reopen (pre-mortem failure #2, P2).
                        disabled={
                          steeringSessionId === s.sessionId ||
                          !(steerDrafts[s.sessionId] ?? "").trim() ||
                          !isSteerable(s)
                        }
                        aria-busy={steeringSessionId === s.sessionId}
                        data-testid={`session-steer-submit-${s.sessionId}`}
                      >
                        {/* handleSteerSubmit (above) calls track() itself on success —
                            not visible to this rule across the function boundary. */}
                        {/* analytics-exempt */}
                        {steeringSessionId === s.sessionId ? "Sending…" : "Send"}
                      </button>
                      <button
                        type="button"
                        className={sectionStyles.steerCancelButton}
                        onClick={handleSteerCancel}
                        data-testid={`session-steer-cancel-${s.sessionId}`}
                      >
                        {/* Closes the composer without taking any action. */}
                        {/* analytics-exempt */}
                        Cancel
                      </button>
                      {steerError && (
                        <span className={sectionStyles.steerError} role="alert">
                          {steerError}
                        </span>
                      )}
                    </div>
                  )}
                  <div className={styles.pipelineGroup} role="group" aria-label="Pipeline">
                    <span className={styles.pipelineLabel}>Pipeline:</span>{" "}
                    {pipelineDisplay.kind === "unrecognized" ? (
                      <span className={styles.pipelineValue}>
                        {`custom (unrecognized mode: '${pipelineDisplay.slug}')`}
                      </span>
                    ) : (
                      <>
                        <span className={styles.pipelineValue}>{pipelineDisplay.name}</span>
                        {pipelineDisplay.drifted && (
                          <>
                            {" "}
                            <span className={styles.pipelineDriftBadge}>(content since changed)</span>
                          </>
                        )}
                      </>
                    )}
                    {/* Story 5.2.4: fallback and drift are independent facts,
                        computed independently by resolveExecutorProvenance,
                        and rendered independently here — both can appear at
                        once, neither suppresses the other. */}
                    {provenance.fallback && (
                      <span
                        className={styles.executorFallbackBadge}
                        aria-label={`Fell back to Claude: ${provenance.fallback.reason}`}
                      >
                        {" "}
                        <span aria-hidden="true">↩</span> Ran on different program
                      </span>
                    )}
                    {provenance.drifted && (
                      <span
                        className={styles.executorDriftBadge}
                        aria-label="Executor config changed since this session ran"
                      >
                        {" "}
                        <span aria-hidden="true">⚙</span> (executor config since changed)
                      </span>
                    )}
                  </div>
                  {!isSynthetic && (s.commitCountSinceSpawn ?? 0) > 0 && (
                    <div className={styles.commitDetail} title={s.lastCommitMessage}>
                      {s.commitCountSinceSpawn} commit{s.commitCountSinceSpawn === 1 ? "" : "s"}
                      {s.lastCommitMessage && <> — {firstLine(s.lastCommitMessage)}</>}
                    </div>
                  )}
                  {/* Synthetic rows' reviewVerdict is shown inside the
                      collapsed SessionDiagnosticPanel above (BlockedNotice /
                      GateVerdictBox readOnly) — showing it again here,
                      always-visible, would both duplicate it and defeat the
                      progressive-disclosure default-collapsed intent. */}
                  {!isSynthetic &&
                    s.reviewVerdict &&
                    (s.reviewVerdict.summary || (s.reviewVerdict.perCriterion?.length ?? 0) > 0) && (
                      <div className={styles.verdictDetail} aria-label="Review verdict detail">
                        {s.reviewVerdict.summary && (
                          <span className={styles.verdictSummary}>
                            <strong>{s.reviewVerdict.overallOutcome}:</strong> {s.reviewVerdict.summary}
                          </span>
                        )}
                        {s.reviewVerdict.perCriterion?.map((c) => (
                          <div key={c.criterionIndex} className={styles.verdictCriterion}>
                            <span>
                              #{c.criterionIndex + 1} {c.outcome}
                            </span>
                            {c.evidence && <span>— {c.evidence}</span>}
                          </div>
                        ))}
                      </div>
                    )}
                </div>
              );
            })}
          </div>
        </CollapsibleGroup>

        {hasMore && (
          // View-only disclosure, no tracked event.
          // analytics-exempt
          <button
            type="button"
            className={sectionStyles.showMoreButton}
            onClick={showAll}
            data-testid="sessions-show-more"
          >
            Show {remaining} more
          </button>
        )}

        {item.totalEstimatedCostUsd > 0 && (
          <p className={styles.sessionTotalCost}>
            Total estimated cost: <strong>${item.totalEstimatedCostUsd.toFixed(4)}</strong>
          </p>
        )}

        {/* Session monitor for the most recent active session. A session is
            only considered active if the item is in the matching lifecycle
            phase — prevents ghost "RUNNING" tiles for sessions that died
            without setting endedAt. `active` can never resolve to a
            jules_work row today (statusToRole never maps to "jules_work"),
            but the guard is explicit rather than relying on that — there is
            no PTY behind a Jules cloud session to monitor (Story 3.3.2). */}
        {active && active.role !== "jules_work" && (
          <SessionMonitor sessionId={active.sessionId} sessionRole={active.role} isRunning={true} />
        )}
      </div>
    </CollapsibleSection>
  );
}
