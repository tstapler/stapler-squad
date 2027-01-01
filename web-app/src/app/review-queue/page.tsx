"use client";
// +feature: review-queue session-approval session-triage

import { useState, useEffect, useRef, useCallback, useMemo, Suspense } from "react";
import { usePageView } from "@/lib/analytics/usePageView";
import { useRouter, useSearchParams } from "@/lib/nav";
import { routes } from "@/lib/routes";
import type { Session, ReviewItem } from "@/gen/session/v1/types_pb";
import { SessionSchema, SessionStatus } from "@/gen/session/v1/types_pb";
import { create } from "@bufbuild/protobuf";
import { ReviewQueuePanel } from "@/components/sessions/ReviewQueuePanel";
import type { SessionDetailTab } from "@/components/sessions/SessionDetail";
import { SessionDetail } from "@/components/sessions/SessionDetail";
import { useSessionServiceContext } from "@/lib/contexts/SessionServiceContext";
import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useWatchBacklogItems } from "@/lib/hooks/useWatchBacklogItems";
import { useBacklogSessionIndex } from "@/lib/hooks/useBacklogService";
import { getAvailableActions } from "@/lib/backlog/itemActions";
import { useListAllPendingGuidanceRequestsQuery } from "@/lib/api/guidanceApi";
import { isOwnerActionRequest } from "@/lib/guidance/ownerAction";
import { GuidanceAnswerErrors } from "@/components/guidance/GuidanceAnswerErrors";
import { OwnerActionCards } from "@/components/guidance/OwnerActionCards";
import { useGuidanceAnswering } from "@/components/guidance/useGuidanceAnswering";
import { NeedsYouInPage, NeedsYouLoadError, NeedsYouOverlay } from "@/components/needs-you/NeedsYouQueue";
import { ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE } from "@/lib/features/askOwner";
import { groupEntries, isAskRow } from "@/components/needs-you/model";
import { useFeatureFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import { useFocusTrap } from "@/lib/hooks/useFocusTrap";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { useKeyboard } from "@/lib/hooks/useKeyboard";
import { KeyboardHints } from "@/components/ui/KeyboardHint";
import * as styles from "./page.css";
import { useTrayClearanceRef } from "@/lib/hooks/useTrayClearance";
import { useSelectTiming } from "@/lib/hooks/useSelectTiming";
import { useReviewQueuePrefetch } from "@/lib/hooks/useReviewQueuePrefetch";
import { useReviewQueueFlags } from "@/lib/features/reviewQueueFlags";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import { needsDecision } from "@/components/sessions/queue/queueCounting";
import { WIDE_DETAIL_QUERY } from "@/components/sessions/queue/queueDetailMode";
import { usePaneEscape } from "@/components/sessions/queue/usePaneEscape";
import { QueueModeFrame } from "@/components/sessions/queue/QueueModeFrame";
import { QueueDenseChrome } from "@/components/sessions/queue/QueueDenseChrome";
import { QueueShortcutHelp } from "@/components/sessions/queue/QueueShortcutHelp";
import { useQueueSequence } from "@/components/sessions/queue/useQueueSequence";
import { useQueueDenseKeys } from "@/components/sessions/queue/useQueueDenseKeys";
import { getSingleCharEnabled, useSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { useOpensAskFirst, useQueueDetail } from "@/components/sessions/queue/useQueueDetail";
import { useQueueWriteGate } from "@/components/sessions/queue/useQueueWriteGate";
import type { SelectionOrigin } from "@/lib/telemetry/selectToReady";

// Stable reference — useWatchBacklogItems only reruns its connection effects when the
// joined filter key changes, but a fresh array literal every render is still bad hygiene.
const PLAN_REVIEW_STATUS_FILTER = ["ready", "queued"];

// Construct a minimal Session from ReviewItem data for immediate modal opening
// before the session list has finished loading.
function sessionFromReviewItem(item: ReviewItem): Session {
  return create(SessionSchema, {
    id: item.sessionId,
    title: item.sessionName,
    path: item.path,
    workingDir: item.workingDir,
    branch: item.branch,
    status: item.status,
    program: item.program,
    tags: item.tags,
  });
}

function ReviewQueueContent() {
  const trayClearanceRef = useTrayClearanceRef();
  const searchParams = useSearchParams();
  const router = useRouter();
  const [selectedSession, setSelectedSession] = useState<Session | null>(null);
  const stampNewSelection = useSelectTiming();
  const { density, prefetchCap } = useReviewQueueFlags(!!selectedSession);
  const [selectedTab, setSelectedTab] = useState<SessionDetailTab>("terminal");
  const [isSessionFullscreen, setIsSessionFullscreen] = useState(false);
  const [isHelpOpen, setIsHelpOpen] = useState(false);

  // Auto-advance preference (default: on), persisted to localStorage
  const [autoAdvance, setAutoAdvance] = useState<boolean>(() => {
    if (typeof window === "undefined") return true;
    const stored = localStorage.getItem("review-queue-auto-advance");
    return stored === null ? true : stored === "true";
  });
  const autoAdvanceRef = useRef(autoAdvance);
  useEffect(() => { autoAdvanceRef.current = autoAdvance; }, [autoAdvance]);

  // Ref for focus trap inside the session-detail modal
  const modalContentRef = useRef<HTMLDivElement>(null);
  // Element that opened the modal, so focus can return to it on close. handleSessionClick is
  // the shared funnel for every click-based opener (queue list, working-sessions row), so we
  // capture document.activeElement there. Deep-linking (the searchParams effect below) opens
  // the modal with no click at all — this ref deliberately stays null in that case, since
  // there's no prior focus context to restore to.
  const sessionTriggerRef = useRef<HTMLElement | null>(null);

  // Use the global session service context — avoids a competing WebSocket stream
  const { sessions } = useSessionServiceContext();

  // Backlog items whose plan is awaiting the user's approval — surfaced here so "things
  // needing you" aren't scattered across the board/stuck-items page too.
  const { items: backlogItems } = useWatchBacklogItems({ statusFilter: PLAN_REVIEW_STATUS_FILTER });
  // Agent requests only the owner can unblock (request_owner_action) — second entry point beside Notifications.
  const { data: pendingGuidance, isLoading: guidanceLoading, error: guidanceError } = useListAllPendingGuidanceRequestsQuery(undefined, { pollingInterval: 10000 });
  // `ask_owner` stage:ui: "Needs you" shows every pending question and replaces the owner-action list.
  const needsYouOn = useFeatureFlagValue(ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE);
  const needsYouLoadFailed = needsYouOn && !!guidanceError && !pendingGuidance;
  const needsYouRequests = useMemo(() => (needsYouOn ? pendingGuidance ?? [] : []), [needsYouOn, pendingGuidance]);
  const needsYouEntries = useMemo(() => groupEntries(needsYouRequests), [needsYouRequests]);
  const needsYouSteps = useMemo(() => needsYouEntries.map((e) => ({ id: e.rows[0].id, label: e.title })), [needsYouEntries]);
  const ownerActionRequests = useMemo(
    () => (needsYouOn ? [] : (pendingGuidance ?? []).filter((r) => isOwnerActionRequest(r) && r.scope === "backlog-item" && r.itemId)),
    [needsYouOn, pendingGuidance]
  );
  // A plan asked through `ask_owner` is answered in "Needs you", not listed a second time.
  const planReviewItems = useMemo(() => {
    const asked = new Set(
      needsYouRequests.filter((r) => isAskRow(r) && r.ask.questions.some((q) => q.kind === "plan_review")).map((r) => r.itemId)
    );
    return backlogItems.filter((item) => !asked.has(item.id) && getAvailableActions(item).actions.has("approve_plan"));
  }, [backlogItems, needsYouRequests]);

  const [needsYouFocus, setNeedsYouFocus] = useState<{ rowId?: string }>();
  const [needsYouOpen, setNeedsYouOpen] = useState(false);
  const [unreadFailureRowId, setUnreadFailureRowId] = useState<string>();
  const openNeedsYou = (rowId?: string) => {
    setNeedsYouFocus({ rowId });
    setNeedsYouOpen(true);
  };
  // `?ask=<row id>` (push and Slack links) is used once, so Back and a second click behave.
  const askParam = searchParams.get("ask");
  useEffect(() => {
    if (!needsYouOn || !askParam) return;
    openNeedsYou(askParam);
    const rest = new URLSearchParams(searchParams.toString());
    rest.delete("ask");
    router.replace(rest.size ? `/review-queue?${rest}` : "/review-queue", { resetScroll: false });
  }, [needsYouOn, askParam, searchParams, router]);
  // The legacy group stays once shown, so the results of the last answers can still be read.
  const [needsYouSeen, setNeedsYouSeen] = useState(false);
  if (!needsYouSeen && needsYouRequests.length > 0) setNeedsYouSeen(true);

  const answering = useGuidanceAnswering();

  // Backlog-origin index for the badge shown on backlog-automation-dispatched sessions
  const { index: backlogSessionIndex } = useBacklogSessionIndex();

  // Acknowledge function for dismissing sessions from the modal.
  // allQueueItems is the unfiltered Redux store list — used as the existence oracle in the
  // "deleted externally" effect below so that a status transition to ACTIVE/PROCESSING
  // (which filters the session from the visible queue) does not spuriously trigger auto-advance.
  const { acknowledgeSession, items: allQueueItems, error: queueError, lastUpdatedAt: queueUpdatedAt } = useReviewQueueContext();

  // Review queue items for navigation (next/previous)
  const [reviewQueueItems, setReviewQueueItems] = useState<Session[]>([]);
  // Full ReviewItem data for fallback session construction before sessions load
  const [queueItems, setQueueItems] = useState<ReviewItem[]>([]);

  // Sessions that are simply busy (creating/active) rather than waiting on the user — shown
  // separately so "needs you" (the queue below) and "still working, leave it" don't blur
  // together into one undifferentiated list.
  // A queue item's sessionId is the session's title for live sessions, not its uuid, so match both.
  // Built from the unfiltered pool: a session hidden by a queue filter still needs you, so it is not "working".
  const attentionSessionIds = useMemo(
    () => new Set(allQueueItems.map((i) => i.sessionId)),
    [allQueueItems]
  );
  const workingSessions = useMemo(
    () =>
      sessions.filter(
        (s) =>
          (s.status === SessionStatus.ACTIVE || s.status === SessionStatus.CREATING) &&
          !attentionSessionIds.has(s.id) && !attentionSessionIds.has(s.title)
      ),
    [sessions, attentionSessionIds]
  );

  const queueSessionIds = useMemo(() => reviewQueueItems.map((s) => s.id), [reviewQueueItems]);
  useReviewQueuePrefetch({ sessionIds: queueSessionIds, selectedId: selectedSession?.id ?? null, cap: prefetchCap });

  // Refs to avoid stale closures inside setTimeout callbacks
  const reviewQueueItemsRef = useRef<Session[]>([]);
  const selectedSessionRef = useRef<Session | null>(null);

  useEffect(() => { reviewQueueItemsRef.current = reviewQueueItems; }, [reviewQueueItems]);
  useEffect(() => { selectedSessionRef.current = selectedSession; }, [selectedSession]);
  const singleCharEnabled = useSingleCharEnabled();
  const wide = useMediaQuery(WIDE_DETAIL_QUERY); // read once here and passed down
  const opensAskFirst = useOpensAskFirst(density === "dense", wide);
  const queueItemsRef = useRef<ReviewItem[]>([]);
  useEffect(() => { queueItemsRef.current = queueItems; }, [queueItems]);
  // A question's session may be hidden or gone from the queue, so the home page resolves it.
  const openSessionByUuid = (uuid: string) => router.push(routes.sessionDetail(uuid));
  // Re-selecting the open session does not remount its terminal, so it must not start a sample; an
  // ask-first item mounts none either, and stamps when the operator opens the terminal.
  const stampSelection = useCallback(
    (id: string, origin: SelectionOrigin) => {
      if (selectedSessionRef.current?.id === id) return;
      if (opensAskFirst(queueItemsRef.current.find((i) => i.sessionId === id))) return;
      stampNewSelection(id, origin);
    },
    [stampNewSelection, opensAskFirst],
  );

  // Dense layout history (R3): opening pushes one entry, stepping replaces it, closing returns to the list
  // entry, so Back leaves the detail instead of walking the queue. Legacy keeps a push per step.
  const dense = density === "dense";
  const writeGate = useQueueWriteGate(!!queueError, queueUpdatedAt, dense); // one gate for the list and the detail
  const split = wide && dense; // V3: the detail is a right pane, not a modal
  const openedByPush = useRef(false);
  const stepTo = (id: string) => {
    const url = `/review-queue?session=${id}`;
    if (dense) router.replace(url);
    else router.push(url);
  };
  const leaveDetail = () => {
    if (dense && openedByPush.current) router.back();
    else if (dense) router.replace("/review-queue");
    else router.push("/review-queue");
    openedByPush.current = false;
  };
  // Browser Back from an open detail removes ?session=; close the modal to match.
  const previousSessionParam = useRef<string | null>(null);
  useEffect(() => {
    const id = searchParams.get("session");
    const was = previousSessionParam.current;
    previousSessionParam.current = id;
    if (dense && was && !id && selectedSessionRef.current) {
      openedByPush.current = false;
      setSelectedSession(null);
    }
  }, [searchParams, dense]);

  // Trap focus inside the session-detail modal while it is open
  useFocusTrap(modalContentRef, !!selectedSession && !split, sessionTriggerRef);

  // Global keyboard shortcuts for this page
  useKeyboard({
    ...(dense ? {} : { "?": () => { if (getSingleCharEnabled()) setIsHelpOpen((v) => !v); } }), // dense: useQueueDenseKeys owns ?, [ and ]
    Escape: () => {
      if (dense && !isHelpOpen) return; // dense: usePaneEscape closes the detail; both firing would navigate twice
      if (isHelpOpen) {
        setIsHelpOpen(false);
      } else if (selectedSession) {
        handleCloseSessionDetail();
      }
    },
  });

  // Handle deep linking from notifications - auto-open session from URL.
  // Uses queueItems as fallback so the modal opens even before the session list loads.
  useEffect(() => {
    const sessionId = searchParams.get("session");
    if (!sessionId) return;
    const fromSessions = sessions.find((s) => s.id === sessionId);
    const fromQueue = queueItems.find((i) => i.sessionId === sessionId);
    const session = fromSessions ?? (fromQueue ? sessionFromReviewItem(fromQueue) : undefined);
    if (session) {
      stampSelection(session.id, "deep_link");
      setSelectedSession(session);
      setSelectedTab("terminal");
    }
  }, [searchParams, sessions, queueItems, stampSelection]);

  const handleSessionClick = (sessionId: string) => {
    // Captured synchronously (before any state change) so it reflects the actual
    // clicked element even though this handler is reached via callback indirection
    // from multiple distinct buttons (working-sessions list, ReviewQueuePanel rows).
    sessionTriggerRef.current = document.activeElement as HTMLElement;
    // Try full session data first; fall back to queue item data so the modal
    // always opens immediately regardless of whether the session list has loaded.
    const fromSessions = sessions.find((s) => s.id === sessionId);
    const fromQueue = queueItems.find((i) => i.sessionId === sessionId);
    const session = fromSessions ?? (fromQueue ? sessionFromReviewItem(fromQueue) : undefined);
    const detailAlreadyOpen = !!selectedSessionRef.current;
    if (session) {
      stampSelection(session.id, "click");
      setSelectedSession(session);
      setSelectedTab("terminal");
    }
    // A click while a detail is open (the ] and [ shortcuts) is a step: replace, so Close still needs one Back.
    if (dense && detailAlreadyOpen) {
      stepTo(sessionId);
      return;
    }
    openedByPush.current = true;
    router.push(`/review-queue?session=${sessionId}`);
  };

  // Dense steps the one sequence (sessions, questions, plans); a non-session hop opens the backlog item, as the lanes do.
  const sequence = useQueueSequence({
    sessions: reviewQueueItems, ownerActionRequests, planReviewItems, selectedId: selectedSession?.id ?? null, needsYou: needsYouSteps,
  });
  const stepBy = (dir: 1 | -1) => {
    if (dense) {
      const hop = sequence.resolveStep(dir);
      if (hop?.kind === "needs-you") {
        if (selectedSession) handleCloseSessionDetail();
        openNeedsYou(hop.rowId);
        return;
      }
      if (hop?.kind === "backlog") { router.push(`/backlog?item=${encodeURIComponent(hop.itemId)}`); return; }
      const target = hop && reviewQueueItems.find((s) => s.id === hop.id);
      if (!target) return;
      if (!selectedSession) { handleSessionClick(target.id); return; }
      stampSelection(target.id, "step");
      setSelectedSession(target);
      stepTo(target.id);
      return;
    }
    if (!selectedSession || reviewQueueItems.length === 0) return;
    const currentIndex = reviewQueueItems.findIndex((s) => s.id === selectedSession.id);
    const target = reviewQueueItems[dir === 1 ? (currentIndex + 1) % reviewQueueItems.length : currentIndex === 0 ? reviewQueueItems.length - 1 : currentIndex - 1];
    stampSelection(target.id, "step");
    setSelectedSession(target);
    stepTo(target.id);
  };
  const handleNextSession = () => stepBy(1);
  const handlePreviousSession = () => stepBy(-1);
  useQueueDenseKeys({ enabled: dense, blocked: isHelpOpen, onStep: stepBy, onToggleHelp: () => setIsHelpOpen((v) => !v), onCloseHelp: () => setIsHelpOpen(false) });

  const handleCloseSessionDetail = () => {
    leaveDetail();
    // Close the modal
    setSelectedSession(null);
  };
  useEffect(() => { if (split) setIsSessionFullscreen(false); }, [split]);
  usePaneEscape(dense && !!selectedSession && !isHelpOpen, handleCloseSessionDetail, modalContentRef);

  // Stable callback for ReviewQueuePanel to report items — avoids infinite render loop.
  // Separating the queueSessions computation into its own effect prevents a re-render
  // cycle where an inline onItemsChange reference change triggers the panel's useEffect,
  // which calls setReviewQueueItems with a new array, which triggers a parent re-render,
  // which creates a new onItemsChange reference… blocking Next.js navigation forever.
  const handleItemsChange = useCallback((incomingItems: ReviewItem[]) => {
    setQueueItems(incomingItems);
  }, []);

  // Recompute reviewQueueItems whenever queueItems or sessions change.
  useEffect(() => {
    const queueSessions = queueItems.map(
      (item) => sessions.find((s) => s.id === item.sessionId) ?? sessionFromReviewItem(item)
    );
    setReviewQueueItems(queueSessions);
  }, [queueItems, sessions]);

  // Auto-advance to the next queue item after resolving the current one.
  // resolvedSessionId: the session that was just resolved (exclude from next-item search
  //   to handle the race where WebSocket hasn't removed it yet).
  const handleAutoAdvance = useCallback((resolvedSessionId?: string, force = false) => {
    setTimeout(() => {
      if (!force && !autoAdvanceRef.current) return; // Auto-advance disabled by user preference

      const currentItems = reviewQueueItemsRef.current;
      const currentSelected = selectedSessionRef.current;

      // Exclude the just-resolved session to avoid advancing to it again
      const remainingItems = resolvedSessionId
        ? currentItems.filter((s) => s.id !== resolvedSessionId)
        : currentItems;

      if (remainingItems.length === 0) {
        // Queue is empty — close modal and let the completion state show
        leaveDetail();
        setSelectedSession(null);
        return;
      }

      if (!currentSelected) return;

      // Advance among what still needs a decision; informational items are only a fallback when nothing does.
      const infoIds = new Set(queueItemsRef.current.filter((i) => !needsDecision(i)).map((i) => i.sessionId));
      const decisionRemaining = remainingItems.filter((s) => !infoIds.has(s.id));
      const pool = decisionRemaining.length > 0 ? decisionRemaining : remainingItems;

      // The operator stepped to another item during the delay: leave them where they are.
      if (resolvedSessionId && currentSelected.id !== resolvedSessionId && remainingItems.some((s) => s.id === currentSelected.id)) return;

      const currentIdx = pool.findIndex((s) => s.id === currentSelected.id);

      if (currentIdx !== -1) {
        // Current session is still in the queue; advance to the next one (circular)
        const nextIdx = (currentIdx + 1) % pool.length;
        const next = pool[nextIdx];
        stampSelection(next.id, "auto_advance");
        setSelectedSession(next);
        stepTo(next.id);
      } else {
        // Current session was removed — navigate to the item at the same position
        const resolvedIdx = resolvedSessionId
          ? currentItems.findIndex((s) => s.id === resolvedSessionId)
          : 0;
        const targetIdx = Math.min(Math.max(resolvedIdx, 0), pool.length - 1);
        const next = pool[targetIdx];
        stampSelection(next.id, "auto_advance");
        setSelectedSession(next);
        stepTo(next.id);
      }
    }, 300);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [router, stampSelection, dense]);

  // Called when the user acknowledges a session from the queue list while the modal is open.
  // Only triggers auto-advance if it's the currently selected session being dismissed.
  const handleAcknowledged = useCallback((sessionId: string) => {
    if (selectedSessionRef.current?.id === sessionId) {
      handleAutoAdvance(sessionId);
    }
  }, [handleAutoAdvance]);

  // Called when the user clicks the dismiss button in the session detail modal.
  // Acknowledges the current session and auto-advances to the next queue item.
  const dismissingId = useRef<string | null>(null);
  const handleDismissFromQueue = useCallback(async () => {
    const current = selectedSessionRef.current;
    if (!current || dismissingId.current === current.id) return;
    dismissingId.current = current.id; // a second tap would otherwise skip the item after next
    try {
      await acknowledgeSession(current.id);
    } finally {
      dismissingId.current = null;
    }
    handleAutoAdvance(current.id, true); // explicit dismiss always advances regardless of auto-advance setting
  }, [acknowledgeSession, handleAutoAdvance]);

  // Auto-advance when the currently selected session is deleted externally (not via dismiss/acknowledge).
  // Uses allQueueItems (the unfiltered Redux store) rather than reviewQueueItems (visible filtered list)
  // so that a session transitioning to ACTIVE/PROCESSING — which is filtered from the visible queue but
  // remains in the store — does not incorrectly trigger auto-advance.
  // reviewQueueItems is kept as the dep so the effect fires when the visible queue changes (the moment
  // we need to re-evaluate), but the guard checks allQueueItems to distinguish "filtered out" from "removed".
  // force=false so the user's auto-advance preference is respected even on genuine removals (e.g. after
  // approving/denying a permission request — the user may still want to watch the session continue).
  useEffect(() => {
    if (!selectedSession) return;
    const stillInQueue = allQueueItems.some((item) => item.sessionId === selectedSession.id);
    if (!stillInQueue) {
      handleAutoAdvance(selectedSession.id);
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [reviewQueueItems]);

  // The visible list drops a session that turns ACTIVE while it is open; without the store fallback the detail
  // loses its queue config and flips to the legacy header.
  const selectedQueueItem = selectedSession
    ? queueItems.find((i) => i.sessionId === selectedSession.id) ?? allQueueItems.find((i) => i.sessionId === selectedSession.id)
    : undefined;
  const nextQueueTitle = dense ? sequence.nextLabel : selectedSession && reviewQueueItems.length > 1
    ? reviewQueueItems[(reviewQueueItems.findIndex((s) => s.id === selectedSession.id) + 1) % reviewQueueItems.length]?.title
    : undefined;
  const openTerminalFromAsk = useCallback((id: string) => stampNewSelection(id, "click"), [stampNewSelection]);
  const queueDetail = useQueueDetail({
    enabled: dense, wide, gate: writeGate, item: selectedQueueItem, nextTitle: nextQueueTitle, onSkip: handleDismissFromQueue,
    onResolved: handleAutoAdvance, onOpenTerminal: openTerminalFromAsk,
  });

  // Queue position for the header badge ("2 of 5")
  const queuePosition = dense ? sequence.position : selectedSession
    ? reviewQueueItems.findIndex((s) => s.id === selectedSession.id) + 1
    : 0;
  const queueTotal = dense ? sequence.total : reviewQueueItems.length;
  const selectedSessionBacklogEntry = selectedSession ? backlogSessionIndex.get(selectedSession.id) : undefined;

  const detailView = selectedSession && (
    <SessionDetail
      key={selectedSession.id}
      session={selectedSession}
      onClose={handleCloseSessionDetail}
      onFullscreenChange={setIsSessionFullscreen}
      initialTab="terminal"
      showNavigation={queueTotal > 1}
      onNext={handleNextSession}
      onPrevious={handlePreviousSession}
      onApprovalResolved={() => handleAutoAdvance(selectedSession.id)}
      onDismissFromQueue={handleDismissFromQueue}
      queuePosition={queuePosition}
      queueTotal={queueTotal}
      backlogItemId={selectedSessionBacklogEntry?.itemId}
      backlogEntry={selectedSessionBacklogEntry}
      queueDetail={queueDetail}
    />
  );

  return (
    <QueueModeFrame density={density}>
    <div className={split ? `${styles.page} ${styles.pageSplit}` : styles.page}>
      <div ref={trayClearanceRef} id="main-content" className={split ? `${styles.main} ${styles.mainSplit}` : styles.main}>
        <GuidanceAnswerErrors errors={answering.errors} onDismiss={answering.dismissError} />
        {needsYouLoadFailed && <NeedsYouLoadError />}
        {density !== "dense" && ownerActionRequests.length > 0 && (
          <section className={styles.inlineSection} aria-label="Pending questions" data-testid="owner-action-section">
            <h3 className={styles.inlineSectionTitle}>
              Pending Questions
              <span className={styles.inlineSectionCount}>{ownerActionRequests.length}</span>
            </h3>
            <OwnerActionCards requests={ownerActionRequests} answering={answering} testIdPrefix="owner-action-item" scroll />
          </section>
        )}

        {density !== "dense" && needsYouOn && needsYouSeen && (
          <NeedsYouInPage requests={needsYouRequests} focus={needsYouFocus} onOpenSession={openSessionByUuid} />
        )}

        {density !== "dense" && planReviewItems.length > 0 && (
          <section className={styles.inlineSection} aria-label="Plan reviews" data-testid="plan-review-section">
            <h3 className={styles.inlineSectionTitle}>
              Plan Reviews
              <span className={styles.inlineSectionCount}>{planReviewItems.length}</span>
            </h3>
            <div className={styles.inlineSectionList}>
              {planReviewItems.map((item) => (
                <button
                  key={item.id}
                  className={styles.inlineSectionRow}
                  onClick={() => router.push(`/backlog?item=${item.id}`)}
                  data-testid={`plan-review-item-${item.id}`}
                >{/* analytics-exempt */}
                  <span>{item.title}</span>
                  <span className={styles.inlineSectionRowMeta}>Plan awaiting approval</span>
                </button>
              ))}
            </div>
          </section>
        )}

        {density !== "dense" && workingSessions.length > 0 && (
          <section className={styles.inlineSection} aria-label="Currently working sessions" data-testid="working-sessions-section">
            <h3 className={styles.inlineSectionTitle}>
              Currently Working
              <span className={styles.inlineSectionCount}>{workingSessions.length}</span>
            </h3>
            <div className={styles.inlineSectionList}>
              {workingSessions.map((s) => (
                <button
                  key={s.id}
                  className={styles.inlineSectionRow}
                  onClick={() => handleSessionClick(s.id)}
                  data-testid={`working-session-${s.id}`}
                >{/* analytics-exempt */}
                  <span>{s.title}</span>
                  <span className={styles.inlineSectionRowMeta}>
                    {s.status === SessionStatus.CREATING ? "Queued" : "In progress"} — nothing to do yet
                  </span>
                </button>
              ))}
            </div>
          </section>
        )}

        <ReviewQueuePanel
          density={density}
          writeGate={writeGate}
          denseChrome={dense ? { onShowShortcuts: () => setIsHelpOpen(true), sequenceTotal: sequence.total, lanes: (
            <QueueDenseChrome ownerActionRequests={ownerActionRequests} answering={answering} planReviewItems={planReviewItems} workingSessions={workingSessions}
              onOpenBacklogItem={(id) => router.push(`/backlog?item=${encodeURIComponent(id)}`)} onOpenSession={handleSessionClick}
              needsYou={needsYouOn ? { count: needsYouEntries.length, failed: unreadFailureRowId !== undefined, open: () => openNeedsYou(unreadFailureRowId) } : undefined} />
          ) } : undefined}
          onSessionClick={handleSessionClick}
          onItemsChange={handleItemsChange}
          onAcknowledged={handleAcknowledged}
          autoAdvance={autoAdvance}
          onAutoAdvanceChange={(val) => {
            setAutoAdvance(val);
            localStorage.setItem("review-queue-auto-advance", String(val));
          }}
        />
      </div>

      {/* Session detail: a right pane beside the list in the dense desktop layout, otherwise the modal. */}
      {split ? (
        <aside className={styles.pane} aria-label="Selected item" data-testid="queue-detail-pane">
          {selectedSession ? (
            <div ref={modalContentRef} className={styles.paneContent} role="region" aria-label={selectedSession.title}>{detailView}</div>
          ) : (
            <p className={styles.panePlaceholder}>Select an item to review</p>
          )}
        </aside>
      ) : selectedSession && (
        <div className={styles.modal} onClick={handleCloseSessionDetail}>
          <div
            ref={modalContentRef}
            className={`${styles.modalContent} ${isSessionFullscreen ? styles.modalContentFullscreen : ""}`}
            onClick={(e) => e.stopPropagation()}
            role="dialog"
            data-queue-owned=""
            aria-modal="true"
            aria-label={selectedSession.title}
          >
            {detailView}
          </div>
        </div>
      )}

      {/* Mounted while closed, so a send in flight keeps its results, errors and double-send guard. */}
      {dense && needsYouOn && (
        <NeedsYouOverlay
          open={needsYouOpen}
          loading={guidanceLoading}
          loadFailed={needsYouLoadFailed}
          onUnread={setUnreadFailureRowId}
          requests={needsYouRequests}
          focus={needsYouFocus}
          onClose={() => setNeedsYouOpen(false)}
          onOpenSession={(uuid) => { setNeedsYouOpen(false); openSessionByUuid(uuid); }}
        />
      )}

      {/* Keyboard shortcuts help overlay */}
      {isHelpOpen && (
        <ModalFrame onClose={() => setIsHelpOpen(false)} size="sm">
          <div className={styles.helpOverlayContent} data-queue-owned="">
            <div className={styles.helpOverlayHeader}>
              <ModalHeading>Keyboard Shortcuts</ModalHeading>
              <button
                className={styles.helpOverlayCloseButton}
                onClick={() => setIsHelpOpen(false)}
                aria-label="Close keyboard shortcuts"
              >{/* analytics-exempt */}
                ✕
              </button>
            </div>
            {dense ? <QueueShortcutHelp /> : <KeyboardHints
              hints={[
                { keys: "?", description: "Show / hide this help" },
                { keys: "Escape", description: "Close dialog or modal" },
                { keys: "Enter", description: "Approve pending request (when 1 approval visible)" },
                { keys: ["Shift", "Enter"], description: "Deny pending request (when 1 approval visible)" },
                { keys: "]", description: "Next queue item" },
                { keys: "[", description: "Previous queue item" },
                { keys: ["Shift", "→"], description: "Next session (in modal)" },
                { keys: ["Shift", "←"], description: "Previous session (in modal)" },
              ].filter((h) => singleCharEnabled || !["?", "]", "["].includes(String(h.keys)))}
            />}
            {!dense && singleCharEnabled && (
              <p>You can turn off the single-character shortcuts in Settings, under Keyboard shortcuts.</p>
            )}
          </div>
        </ModalFrame>
      )}

      {/* Floating help button */}
      <button
        className={styles.helpButton}
        onClick={() => setIsHelpOpen(true)}
        aria-label="Show keyboard shortcuts"
        title={singleCharEnabled ? "Keyboard shortcuts (?)" : "Keyboard shortcuts"}
      >{/* analytics-exempt */}
        ?
      </button>
    </div>
    </QueueModeFrame>
  );
}

function ReviewQueueSkeleton() {
  return (
    <div className={styles.page}>
      <div id="main-content" className={styles.main} aria-busy="true" aria-label="Loading review queue">
        <div className={styles.skeletonHeader} />
        <div className={styles.skeletonList}>
          {[1, 2, 3].map((i) => (
            <div key={i} className={styles.skeletonCard} aria-hidden="true" />
          ))}
        </div>
      </div>
    </div>
  );
}

export default function ReviewQueuePage() {
  usePageView();
  return (
    <Suspense fallback={<ReviewQueueSkeleton />}>
      <ReviewQueueContent />
    </Suspense>
  );
}
