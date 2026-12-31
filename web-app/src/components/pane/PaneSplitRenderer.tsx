"use client";

import { useCallback, useRef, useEffect, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { SessionDetail } from "@/components/sessions/SessionDetail";
import { SessionList } from "@/components/sessions/SessionList";
import { SessionBoard } from "@/components/sessions/SessionBoard";
import { SessionListSkeleton } from "@/components/sessions/SessionListSkeleton";
import {
  skeletonRow,
  dot,
  nameBar,
  agentPlaceholder,
  pathBar,
  timeBar,
  actionsSpacer,
} from "@/components/sessions/SessionListSkeleton.css";
import { ErrorState } from "@/components/ui/ErrorState";
import { useSessionViewModeContext } from "@/lib/contexts/SessionViewModeContext";
import { BOARD_COLUMNS } from "@/lib/board/columns";
import type { PaneNode, LeafPane, SplitPane, PaneState, PaneAction, PaneId, SessionDetailTab, PaneViewKind } from "@/lib/pane/paneTypes";
import { getAllLeaves } from "@/lib/pane/paneReducer";
import { useCockpitActions } from "@/lib/contexts/CockpitActionsContext";
import { useSessionServiceContext } from "@/lib/contexts/SessionServiceContext";
import { usePaneContext } from "./PaneContext";
import { PaneHeader } from "./PaneHeader";
import { ResizeHandle } from "./ResizeHandle";
import { MobilePaneTabStrip } from "./MobilePaneTabStrip";
import { SessionPickerDialog } from "./SessionPickerDialog";
import { emptyPaneButton } from "@/styles/pane/sessionPickerDialog.css";
import { useViewport } from "@/components/providers/ViewportProvider";
import { hasVerticalSplit, narrowVisibleChild, planLeafMove } from "@/lib/pane/paneUtils";
import { useScrollRestore } from "@/lib/hooks/useScrollRestore";
import {
  splitContainer,
  leafContainer,
  leafZoomed,
  emptyPaneSlot,
  paneBody,
  sessionListScroll,
  resetLayoutBar,
  resetLayoutButton,
  viewModeToggleBar,
  viewModeToggleButton,
  rendererRoot,
  rendererContent,
} from "@/styles/pane/paneSplit.css";
import { pickerOverlay, pickerLabel } from "@/styles/pane/panePickerOverlay.css";
import { useTrayClearanceRef } from "@/lib/hooks/useTrayClearance";

function getPickerLetter(root: PaneNode, paneId: string): string | null {
  const allLeaves = getAllLeaves(root);
  const eligible = allLeaves.filter((l) => l.viewKind !== "session-list");
  const idx = eligible.findIndex((l) => l.id === paneId);
  return idx >= 0 && idx < 26 ? "ABCDEFGHIJKLMNOPQRSTUVWXYZ"[idx] : null;
}

const BOARD_SKELETON_ROWS_PER_COLUMN = 3;

// Board-shaped loading placeholder — 4 column shells with shimmer rows, shown instead of
// the flat SessionListSkeleton while in board view, so first-load never looks identical to
// a genuinely empty board (ux.md "Loading state", AC31). Reuses SessionListSkeleton's
// shimmer row pieces rather than BoardColumn's own markup/CSS, since BoardColumn.tsx is
// owned by the concurrent Phase 3 work.
function BoardColumnsSkeleton() {
  return (
    <div
      role="status"
      aria-busy="true"
      aria-label="Loading sessions…"
      data-testid="board-columns-skeleton"
      style={{ display: "flex", gap: 16, padding: 16, flex: 1, overflowX: "auto", minHeight: 0 }}
    >
      {BOARD_COLUMNS.map((col) => (
        <div
          key={col.key}
          data-testid={`board-column-skeleton-${col.key}`}
          style={{ width: 320, flexShrink: 0 }}
        >
          <div style={{ fontSize: 12, fontWeight: 600, opacity: 0.6, marginBottom: 8, textTransform: "uppercase" }}>
            {col.label}
          </div>
          {Array.from({ length: BOARD_SKELETON_ROWS_PER_COLUMN }, (_, i) => (
            <div key={i} className={skeletonRow} aria-hidden="true" style={{ marginBottom: 8 }}>
              <div className={dot} />
              <div className={nameBar} />
              <div className={agentPlaceholder} />
              <div className={pathBar} />
              <div className={timeBar} />
              <div className={actionsSpacer} />
            </div>
          ))}
        </div>
      ))}
    </div>
  );
}

interface PaneSplitRendererProps {
  state: PaneState;
  dispatch: React.Dispatch<PaneAction>;
  sessions: Session[];
  windowActive?: boolean;
}

interface PaneNodeProps {
  node: PaneNode;
  state: PaneState;
  dispatch: React.Dispatch<PaneAction>;
  sessions: Session[];
  isMobile: boolean;
  hasSplits: boolean;
  /** Window is the visible one; plumbed to SessionDetail (no-op until Task 4.1.3b). */
  windowActive?: boolean;
}

function PaneNodeComponent({ node, state, dispatch, sessions, isMobile, hasSplits, windowActive }: PaneNodeProps) {
  if (node.type === "leaf") {
    return (
      <PaneLeafComponent
        pane={node}
        state={state}
        dispatch={dispatch}
        sessions={sessions}
        isMobile={isMobile}
        hasSplits={hasSplits}
        windowActive={windowActive}
      />
    );
  }

  return (
    <PaneSplitComponent
      pane={node}
      state={state}
      dispatch={dispatch}
      sessions={sessions}
      isMobile={isMobile}
      hasSplits={hasSplits}
    />
  );
}

interface PaneSplitProps {
  pane: SplitPane;
  state: PaneState;
  dispatch: React.Dispatch<PaneAction>;
  sessions: Session[];
  isMobile: boolean;
  hasSplits: boolean;
  /** Window is the visible one; plumbed to SessionDetail (no-op until Task 4.1.3b). */
  windowActive?: boolean;
}

function PaneSplitComponent({ pane, state, dispatch, sessions, isMobile, hasSplits, windowActive }: PaneSplitProps) {
  const containerRef = useRef<HTMLDivElement>(null);

  // On narrow screens every split collapses to the focused pane, so each pane is a
  // full-screen "page" that MobilePaneTabStrip switches between — a stacked 50/50
  // split leaves two cramped terminals and there is no way to get one full-screen.
  if (isMobile) {
    const visibleNode = narrowVisibleChild(pane, state.focusedPaneId);
    return (
      <PaneNodeComponent
        node={visibleNode}
        state={state}
        dispatch={dispatch}
        sessions={sessions}
        isMobile={isMobile}
        hasSplits={hasSplits}
        windowActive={windowActive}
      />
    );
  }

  return (
    <div
      ref={containerRef}
      className={splitContainer({ direction: pane.direction })}
      style={{ "--split-ratio": String(pane.ratio) } as React.CSSProperties}
    >
      <PaneNodeComponent
        node={pane.first}
        state={state}
        dispatch={dispatch}
        sessions={sessions}
        isMobile={isMobile}
        hasSplits={hasSplits}
        windowActive={windowActive}
      />
      {/* Draggable resize is a desktop affordance — touch dragging a 6px divider is
          impractical, and mobile horizontal splits use a fixed 50/50 ratio instead. */}
      {!isMobile && (
        <ResizeHandle
          splitId={pane.id}
          direction={pane.direction}
          onResize={(splitId: PaneId, ratio: number) =>
            dispatch({ type: "RESIZE_PANE", splitId, ratio })
          }
        />
      )}
      <PaneNodeComponent
        node={pane.second}
        state={state}
        dispatch={dispatch}
        sessions={sessions}
        isMobile={isMobile}
        hasSplits={hasSplits}
        windowActive={windowActive}
      />
    </div>
  );
}

interface PaneLeafProps {
  pane: LeafPane;
  state: PaneState;
  dispatch: React.Dispatch<PaneAction>;
  sessions: Session[];
  isMobile: boolean;
  hasSplits: boolean;
  /** Window is the visible one; plumbed to SessionDetail (no-op until Task 4.1.3b). */
  windowActive?: boolean;
}

function SessionListPaneBody({ pane, dispatch }: { pane: LeafPane; dispatch: React.Dispatch<PaneAction> }) {
  const actions = useCockpitActions();
  const { sessions, loading, error, listSessions, hibernateSession, resumeHibernatedSession } = useSessionServiceContext();
  const { triggerPicker, triggerPickerForceNew, backlogIndex } = usePaneContext();
  const { viewMode, setViewMode } = useSessionViewModeContext();
  // Mobile swaps this pane for the terminal and remounts it on return; restore the scroll.
  const scrollRef = useScrollRestore(`session-list-scroll-${pane.id}`);
  const trayClearanceRef = useTrayClearanceRef();
  const listScrollRef = useCallback(
    (el: HTMLDivElement | null) => {
      scrollRef(el);
      trayClearanceRef(el);
    },
    [scrollRef, trayClearanceRef],
  );
  if (loading) return viewMode === "board" ? <BoardColumnsSkeleton /> : <SessionListSkeleton count={4} />;
  // `error` is useSessionServiceContext's single shared Redux field -- ANY
  // session-mutating RPC (createSession, updateSession, cancelSessionCreation,
  // etc., see useSessionService.ts's dispatch(setError(...)) call sites)
  // writes to this same slot, not just the initial list fetch. Gating the
  // full-pane "Failed to Load Sessions" fallback on `error` alone means an
  // already-successfully-loaded, non-empty list gets replaced by that
  // fallback the moment ANY later mutation fails -- e.g. a routine,
  // client-visible rejection like Omnibar's duplicate-title create error
  // (session-creation-async.spec.ts's "duplicate title keeps the omnibar
  // open with inline error" regression test), which already has its own
  // inline `omnibar-create-error` alert and needs no page-level fallback at
  // all. Only show this fallback when there is nothing else to show --
  // i.e. the list itself is empty because the fetch that would have
  // populated it is what failed.
  if (error && sessions.length === 0) {
    return (
      <ErrorState
        error={error}
        title="Failed to Load Sessions"
        message="Unable to connect to the server."
        onRetry={listSessions}
      />
    );
  }

  const sharedProps = {
    sessions,
    onSessionClick: triggerPicker,
    onSessionOpenInNewPane: triggerPickerForceNew,
    onDeleteSession: actions.onDeleteSession,
    onPauseSession: actions.onPauseSession,
    onResumeSession: actions.onResumeSession,
    onDirectResumeSession: actions.onDirectResumeSession,
    onCloneSession: actions.onCloneSession,
    onNewWorkspaceSession: actions.onNewWorkspaceSession,
    onRenameSession: actions.onRenameSession,
    onRestartSession: actions.onRestartSession,
    onRetryNowSession: actions.onRetryNowSession,
    onArchiveSession: actions.onArchiveSession,
    onUnarchiveSession: actions.onUnarchiveSession,
    onUpdateTags: actions.onUpdateTags,
    onNewSession: actions.onNewSession,
    onCreateCheckpoint: actions.onCreateCheckpoint,
    onListCheckpoints: actions.onListCheckpoints,
    onForkFromCheckpoint: actions.onForkFromCheckpoint,
    onSetRateLimitEnabled: actions.onSetRateLimitEnabled,
    onToggleAutonomousMode: actions.onToggleAutonomousMode,
    onTogglePinned: actions.onTogglePinned,
    onToggleAutoApprove: actions.onToggleAutoApprove,
    onSteerAutonomousSession: actions.onSteerAutonomousSession,
    onClearConversationState: actions.onClearConversationState,
    onHibernateSession: hibernateSession ? (id: string) => void hibernateSession(id) : undefined,
    onResumeHibernatedSession: resumeHibernatedSession ? (id: string) => void resumeHibernatedSession(id) : undefined,
    onFetchArchivedSessions: (includeArchived: boolean) => /* analytics-exempt */ void listSessions({ includeArchived }),
    onFetchHiddenSessions: (includeHidden: boolean) => /* analytics-exempt */ void listSessions({ includeHidden }),
    storageKeyPrefix: `pane-${pane.id}.`,
    backlogIndex,
  };

  return (
    <>
      <div className={viewModeToggleBar} role="group" aria-label="Session view">
        <button
          type="button"
          data-testid="session-view-mode-list"
          className={viewModeToggleButton({ active: viewMode === "list" })}
          aria-pressed={viewMode === "list"}
          onClick={() => setViewMode("list")}
        >
          {/* analytics-exempt */}
          List
        </button>
        <button
          type="button"
          data-testid="session-view-mode-board"
          className={viewModeToggleButton({ active: viewMode === "board" })}
          aria-pressed={viewMode === "board"}
          onClick={() => setViewMode("board")}
        >
          {/* analytics-exempt */}
          Board
        </button>
      </div>
      {/* Announces the view switch to screen-reader users, who otherwise get no
          feedback that the toggle buttons above changed anything. */}
      <div
        role="status"
        aria-live="polite"
        aria-atomic="true"
        style={{ position: "absolute", width: 1, height: 1, overflow: "hidden", clip: "rect(0,0,0,0)" }}
      >
        {viewMode === "board" ? `Board view, showing ${sessions.length} sessions` : `List view, showing ${sessions.length} sessions`}
      </div>
      <div ref={listScrollRef} className={sessionListScroll} data-testid="session-list-scroll">
        {viewMode === "board" ? (
          <SessionBoard {...sharedProps} />
        ) : (
          <SessionList {...sharedProps} />
        )}
      </div>
    </>
  );
}

function PaneLeafComponent({ pane, state, dispatch, sessions, isMobile, hasSplits, windowActive }: PaneLeafProps) {
  const { pickerPendingSession, cancelPicker, backlogIndex } = usePaneContext();
  const isFocused = state.focusedPaneId === pane.id;
  const isZoomed = state.zoomedPaneId === pane.id;
  const pickerLetter = pickerPendingSession ? getPickerLetter(state.root, pane.id) : null;
  const session = pane.viewKind === "session-detail" && pane.sessionId
    ? sessions.find((s) => s.id === pane.sessionId) ?? null
    : null;
  const sessionBacklogEntry = session ? backlogIndex.get(session.id) : undefined;

  const handleFocus = () => dispatch({ type: "FOCUS_PANE", paneId: pane.id });

  // Focus on pointerdown, not click: a click handler here runs after the content's own and would undo a
  // focus change it made (opening a session from the list). Native, because a pooled terminal is a React
  // portal whose events never reach this component's React handlers.
  const leafRef = useRef<HTMLDivElement>(null);
  const isFocusedRef = useRef(isFocused);
  isFocusedRef.current = isFocused;
  useEffect(() => {
    const el = leafRef.current;
    if (!el) return;
    const focusLeaf = () => {
      if (!isFocusedRef.current) dispatch({ type: "FOCUS_PANE", paneId: pane.id });
    };
    // Enter/Space and assistive tech send click with no pointerdown (detail 0). Capture runs before the
    // content's handlers, so it cannot undo their focus change.
    const focusOnKeyboardClick = (e: MouseEvent) => {
      if (e.detail === 0) focusLeaf();
    };
    el.addEventListener("pointerdown", focusLeaf);
    el.addEventListener("click", focusOnKeyboardClick, true);
    return () => {
      el.removeEventListener("pointerdown", focusLeaf);
      el.removeEventListener("click", focusOnKeyboardClick, true);
    };
  }, [dispatch, pane.id]);
  const handleClose = () => dispatch({ type: "CLOSE_PANE", paneId: pane.id });
  const handleZoom = () => dispatch({ type: "ZOOM_PANE", paneId: pane.id });
  const handleTabChange = (tab: SessionDetailTab) =>
    dispatch({ type: "ASSIGN_TAB", paneId: pane.id, tab });
  const handleSplitVertical = () =>
    dispatch({ type: "SPLIT_PANE", paneId: pane.id, direction: "vertical" });
  const handleSplitHorizontal = () =>
    dispatch({ type: "SPLIT_PANE", paneId: pane.id, direction: "horizontal" });
  const handleSetView = (viewKind: PaneViewKind) =>
    dispatch({ type: "SET_PANE_VIEW", paneId: pane.id, viewKind });

  const [dropActive, setDropActive] = useState(false);
  const [pickerOpen, setPickerOpen] = useState(false);

  // Only the header grip starts a drag: a draggable body would hijack text selection in the terminal.
  const handleDragStart = (e: React.DragEvent) => {
    e.dataTransfer.setData("text/pane-id", pane.id);
    e.dataTransfer.effectAllowed = "move";
    const leaf = (e.currentTarget as HTMLElement).closest<HTMLElement>("[data-pane-leaf]");
    if (leaf) e.dataTransfer.setDragImage(leaf, 24, 16);
  };

  const handleDragOver = (e: React.DragEvent) => {
    if (!hasSplits) return;
    e.preventDefault();
    e.dataTransfer.dropEffect = "move";
    setDropActive(true);
  };

  const handleDrop = (e: React.DragEvent) => {
    e.preventDefault();
    setDropActive(false);
    const sourcePaneId = e.dataTransfer.getData("text/pane-id");
    if (sourcePaneId && sourcePaneId !== pane.id) {
      dispatch({ type: "SWAP_PANES", paneId: sourcePaneId, targetPaneId: pane.id });
    }
  };

  return (
    <div
      ref={leafRef}
      className={`${leafContainer({ focused: isFocused && hasSplits })}${isZoomed ? ` ${leafZoomed}` : ""}`}
      data-focused={isFocused ? "true" : "false"}
      data-testid={`pane-leaf-${pane.id}`}
      data-context="cockpit"
      data-pane-leaf=""
      data-drop-active={dropActive ? "true" : "false"}
      onDragOver={handleDragOver}
      onDragLeave={(e) => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDropActive(false); }}
      onDrop={handleDrop}
    >
      <PaneHeader
        pane={pane}
        sessions={sessions}
        isFocused={isFocused}
        onClose={handleClose}
        onFocus={handleFocus}
        onZoom={handleZoom}
        onSetView={handleSetView}
        splitButtonVisible={!isMobile}
        onSplitVertical={handleSplitVertical}
        onSplitHorizontal={handleSplitHorizontal}
        onDragStart={hasSplits && !isMobile ? handleDragStart : undefined}
      />
      <div className={paneBody}>
        {pane.viewKind === "session-list" ? (
          <SessionListPaneBody pane={pane} dispatch={dispatch} />
        ) : session ? (
          <SessionDetail
            key={`${pane.id}-${pane.sessionId}`}
            session={session}
            onClose={handleClose}
            onFullscreenChange={() => {}}
            onTabChange={handleTabChange}
            initialTab={pane.activeTab}
            embedded={true}
            isActive={isFocused}
            windowActive={windowActive}
            backlogItemId={sessionBacklogEntry?.itemId}
            backlogEntry={sessionBacklogEntry}
          />
        ) : (
          <div className={emptyPaneSlot}>
            <span>This pane is empty</span>
            <button type="button" className={emptyPaneButton} onClick={() => setPickerOpen(true)} data-testid={`pane-choose-session-${pane.id}`}>
              {/* analytics-exempt */}
              Choose a session…
            </button>
          </div>
        )}
      </div>
      {pickerOpen && (
        <SessionPickerDialog
          sessions={sessions}
          openSessionIds={new Set(getAllLeaves(state.root).flatMap((l) => (l.sessionId ? [l.sessionId] : [])))}
          onClose={() => setPickerOpen(false)}
          onPick={(sessionId) => {
            dispatch({ type: "ASSIGN_SESSION", paneId: pane.id, sessionId });
            dispatch({ type: "FOCUS_PANE", paneId: pane.id });
            setPickerOpen(false);
          }}
        />
      )}
      {pickerLetter && (
        <div
          className={pickerOverlay}
          onClick={(e) => {
            e.stopPropagation();
            if (!pickerPendingSession) return;
            dispatch({ type: "ASSIGN_SESSION", paneId: pane.id, sessionId: pickerPendingSession.id });
            dispatch({ type: "ASSIGN_TAB", paneId: pane.id, tab: "terminal" });
            cancelPicker();
          }}
          aria-label={`Open session in this pane (press ${pickerLetter})`}
          role="button"
          tabIndex={0}
        >
          {/* analytics-exempt */}
          <span className={pickerLabel}>{pickerLetter}</span>
        </div>
      )}
    </div>
  );
}

/**
 * PaneSplitRenderer — root renderer for the pane tree.
 * Renders the full recursive pane layout.
 */
export function PaneSplitRenderer({ state, dispatch, sessions, windowActive = true }: PaneSplitRendererProps) {
  const { isMobile, isFoldable } = useViewport();
  // Collapse split panes for any viewport below 900px (mobile + foldable) — BottomNav is
  // visible there and single-pane + MobilePaneTabStrip gives a better UX than cramped splits.
  const isNarrow = isMobile || isFoldable;
  const allLeaves = getAllLeaves(state.root);
  const hasMultiplePanes = allLeaves.length > 1;
  // Show tab strip on narrow screens whenever there are multiple panes — vertical splits
  // collapse to one visible pane and need the strip to switch; horizontal splits keep both
  // visible but still benefit from the strip's "+" add-pane button.
  const showMobileTabStrip = isNarrow && hasMultiplePanes;

  // Publish the actual strip height via ResizeObserver so fixed-position elements
  // (e.g. notification toasts) can clear it without hard-coding the pixel value.
  const stripRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    // The var is global: only the visible window may write it, or a hidden window's strip wins.
    if (!windowActive) return;
    if (!showMobileTabStrip) {
      document.documentElement.style.setProperty("--mobile-pane-tab-strip-height", "0px");
      return;
    }
    const el = stripRef.current;
    if (!el) return;
    const update = () => {
      document.documentElement.style.setProperty(
        "--mobile-pane-tab-strip-height",
        `${el.offsetHeight}px`
      );
    };
    const ro = new ResizeObserver(update);
    ro.observe(el);
    update();
    return () => ro.disconnect();
  }, [showMobileTabStrip, windowActive]);

  return (
    <div
      className={rendererRoot}
      data-context="cockpit"
    >
      {/* Reset layout button — desktop window-management chrome; on mobile the
          MobilePaneTabStrip + per-pane close buttons cover the same need without
          eating scarce header space. */}
      {hasMultiplePanes && !isNarrow && (
        <div className={resetLayoutBar}>
          <button
            data-testid="auto-layout-btn"
            className={resetLayoutButton}
            onClick={() => dispatch({ type: "AUTO_LAYOUT", viewportWidth: window.innerWidth })}
            title="Re-arrange panes to fit this screen (keeps all sessions)"
          >
            {/* analytics-exempt */}
            Auto layout
          </button>
          <button
            data-testid="reset-layout-btn"
            className={resetLayoutButton}
            onClick={() => dispatch({ type: "RESET_LAYOUT" })}
            title="Reset to single pane"
          >
            {/* analytics-exempt */}
            Reset layout
          </button>
        </div>
      )}

      <div className={rendererContent}>
        <PaneNodeComponent
          node={state.root}
          state={state}
          dispatch={dispatch}
          sessions={sessions}
          isMobile={isNarrow}
          hasSplits={hasMultiplePanes}
          windowActive={windowActive}
        />
      </div>

      {showMobileTabStrip && (
        <MobilePaneTabStrip
          ref={stripRef}
          leaves={allLeaves}
          focusedPaneId={state.focusedPaneId}
          sessions={sessions}
          onFocus={(paneId: PaneId) => dispatch({ type: "FOCUS_PANE", paneId })}
          onAddPane={() => dispatch({ type: "SPLIT_PANE", paneId: state.focusedPaneId, direction: "horizontal" })}
          onReorder={(fromId: PaneId, toId: PaneId) => {
            const ids = allLeaves.map((l) => l.id);
            const plan = planLeafMove(ids, ids.indexOf(fromId), ids.indexOf(toId), ids.indexOf(state.focusedPaneId));
            for (const [a, b] of plan.swaps) dispatch({ type: "SWAP_PANES", paneId: a, targetPaneId: b });
            // Focus follows the content, not the leaf slot, so the pane you were using stays selected.
            if (plan.swaps.length > 0) dispatch({ type: "FOCUS_PANE", paneId: ids[plan.focusIndex] });
          }}
        />
      )}
    </div>
  );
}
