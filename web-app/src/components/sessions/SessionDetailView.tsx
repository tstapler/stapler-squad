"use client";
// +feature: session-trigger-attribution-badge

import React, { useState, useEffect, useCallback, useRef } from "react";
import { useReviewNavKeys } from "./useReviewNavKeys";
import { useSessionDetailActivity } from "./useSessionDetailActivity";
import { useShortcut } from "@/lib/shortcuts/useShortcut";
import type { LucideIcon } from "lucide-react";
import { Terminal, GitCompare, GitBranch, FolderOpen, ScrollText, Info, Globe, Package, FileText } from "lucide-react";
import { lazyComponent } from "@/lib/lazy";
import type { Session} from "@/gen/session/v1/types_pb";
import { InstanceType, SessionStatus, SessionType } from "@/gen/session/v1/types_pb";
import { DiffViewer } from "./DiffViewer";
import { VcsPanel } from "./VcsPanel";
import { WorkspaceSwitchModal } from "./WorkspaceSwitchModal";
import { SessionLogsTab } from "./SessionLogsTab";
import { FilesTab } from "./FilesTab";
import { BrowserTab } from "./BrowserTab";
import { ArtifactsTab } from "./ArtifactsTab";
import { SessionSummaryPanel } from "./SessionSummaryPanel";
import { RetryHistoryList } from "./RetryHistoryList";
import { CDPStatus } from "@/gen/session/v1/types_pb";
import { ActionBar } from "@/components/ui/ActionBar";
import type { useSessionActions } from "@/lib/hooks/useSessionActions";
import { getApiBaseUrl } from "@/lib/config";
import { getProgramDisplay, isKnownProgram } from "@/lib/constants/programs";
import { useAvailablePrograms } from "@/lib/hooks/useAvailablePrograms";
import { Modal, ModalContent, ModalTitle, ModalFooter } from "@/components/ui/Modal";
import { ResumeSessionModal } from "./ResumeSessionModal";
import { ExportBundleModal } from "./ExportBundleModal";
import { TagEditor } from "./TagEditor";
import { BacklogItemPanel } from "@/components/backlog/BacklogItemPanel";
import { COLLAPSED_BAND_STYLE, useQueueDetailView } from "./queue/useQueueDetailView";
import type { QueueDetailConfig } from "./queue/queueDetail";
import { BacklogOriginBadge } from "@/components/shared/BacklogOriginBadge";
import type { BacklogIndexEntry } from "@/lib/hooks/useBacklogService";
import { GoalPanel } from "./GoalPanel";
import { SessionPullRequestsSection } from "./SessionPullRequestsSection";
import { NotePanel } from "./NotePanel";
import { WorkspacePeersPanel } from "./WorkspacePeersPanel";
import { HandoffSummarySection } from "./HandoffSummarySection";
import { ProviderCapacityBadge } from "./ProviderCapacityBadge";
import { GuidanceRequestPanel } from "@/components/guidance/GuidanceRequestPanel";
import { useShells } from "@/lib/hooks/useShells";
import { useNotifications } from "@/lib/contexts/NotificationContext";
import { markSessionViewed } from "@/lib/utils/viewedSessions";
import { setActiveSessionUUID } from "@/lib/telemetry/active-session";
import { usePublishStackTopOffset } from "@/lib/hooks/usePublishStackTopOffset";
import { ShellTabLabel } from "./ShellTab";
import { NewShellDialog } from "./NewShellDialog";
import { SessionInactiveNotice } from "./SessionInactiveNotice";
import { useTerminalHardFailed } from "@/lib/terminal/terminalConnectionStatus";
import { useWorkflows } from "@/lib/hooks/useWorkflows";
import { attributionBadge } from "./TriggersPanel.css";
import { routes } from "@/lib/routes";
import * as styles from "./SessionDetail.css";
import {
  diffAdded,
  pausedOverlay,
  pausedOverlayIcon,
  pausedOverlayTitle,
  pausedOverlayReason,
  pausedOverlayButton,
  crashedOverlayIcon,
  restartedFromLink,
} from "./SessionDetailView.css";
import { tabDisabled } from "./SessionDetail.css";
import { formatPauseReason } from "@/lib/sessions/formatPauseReason";
import type { SessionDetailTab } from "./SessionDetail";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";

// Epic 6.1 (terminal:resync-stagger), Task 6.1.1.1/6.1.1.5 — stagger queue
// spreading simultaneous multi-instance visibility/focus resyncs (e.g. a
// pooled tmux session with several `TerminalOutput` instances all becoming
// visible within the same tick) across a small jitter window instead of
// firing every `CurrentPaneRequest` in the same event-loop turn.
//
// Deliberately scoped *per-SessionDetailView instance*, not cross-session —
// resolved engineering-triad decision (plan.md Task 6.1.1.5): (1) the
// primary reported failure mode is single-session multi-instance resync,
// which this queue fixes; (2) a cross-session synchronized burst is a
// narrower/rarer case requiring multiple sessions open, sharing a tmux
// socket, AND becoming visible at the same tab-focus instant; (3) a
// cross-session coordinator would need a materially different architecture
// (global mutable scheduling state instead of a component-local queue).
// See `staggerCoordinator_should_NotCoordinateAcrossMultipleSessionDetailViews_When_TwoSessionsBecomeVisibleSimultaneously`
// in the test file for a passing regression test documenting this known gap
// — it should be filed as its own tracked backlog follow-up, not silently
// left undocumented.
//
// Interface Pollution checklist #4 (forwarding-only wrapper): kept as a
// plain class co-located here rather than split into its own file, since
// its only consumer is this component.
const RESYNC_STAGGER_JITTER_MAX_MS = 300;

interface StaggerEntry {
  instanceId: string;
  fire: () => void;
  timer: ReturnType<typeof setTimeout>;
}

export class ResyncStaggerQueue {
  private entries = new Map<string, StaggerEntry>();

  /**
   * Epic 5.2 (`terminal:resync-batching`, default off — go/no-go
   * deliberately deferred, see the doc comment above `schedule()`'s batching
   * branch below). When true, entries scheduled without `preempt` share one
   * timer per coalescing window instead of each getting its own independent
   * jittered timer, so simultaneously-queued resyncs fire together in one
   * synchronous batch rather than spread across the jitter window. Defaults
   * to false so `terminal:resync-stagger`-only callers (batching flag off)
   * are byte-for-byte unaffected — see
   * `staggerCoordinator_should_SendNSeparateRequests_When_BatchingFlagOff`.
   */
  constructor(private batchingEnabled: boolean = false) {}

  /**
   * Reconfigures batching on a live queue instead of requiring a fresh
   * instance. `terminal:resync-batching` is a `useFeatureFlag` value (see
   * `FeatureFlagsContext.tsx`), which can flip while a `SessionDetailView` is
   * already mounted (e.g. toggled from `/settings/features` without a
   * remount) — `useResyncStaggerQueue` used to bake `batchingEnabled` into
   * the constructor only, so a live toggle was silently ignored for the rest
   * of that view's lifetime. `schedule()`/`scheduleBatched()` read
   * `this.batchingEnabled` fresh on every call, so flipping this field takes
   * effect on the next `schedule()` call — it never touches entries already
   * queued under the old mode, so nothing in flight is dropped or
   * duplicated. */
  setBatchingEnabled(batchingEnabled: boolean): void {
    this.batchingEnabled = batchingEnabled;
  }

  /** Enqueues `fire` with a random 0-300ms jitter delay, unless `preempt` is
   * set — in which case it fires immediately (Task 6.1.1.3: "newly-focused
   * preempts queued"), without clearing other already-queued entries. */
  schedule(instanceId: string, fire: () => void, opts: { preempt: boolean }): void {
    this.clear(instanceId);
    if (opts.preempt) {
      fire();
      return;
    }
    if (this.batchingEnabled) {
      this.scheduleBatched(instanceId, fire);
      return;
    }
    const delay = Math.random() * RESYNC_STAGGER_JITTER_MAX_MS;
    const timer = setTimeout(() => {
      this.entries.delete(instanceId);
      fire();
    }, delay);
    this.entries.set(instanceId, { instanceId, fire, timer });
    // Task 7.1.1.1 (Epic 7.1 observability) — this.entries.size right after
    // insertion is the current burst size: how many resync requests are
    // queued together (across every instance sharing this per-view queue) at
    // the moment a new one joins. Logged on every enqueue rather than only
    // once per burst so the size is visible mid-burst, not just at its start.
    console.debug(`[resync-stagger] burst size=${this.entries.size} instanceId=${instanceId}`);
  }

  /**
   * Task 5.2.1.3 — client-side half of the `terminal:resync-batching` go/no-go
   * (ADR-006; requirements.md Unresolved Question #1). All non-preempt
   * entries scheduled while a coalescing window is open share that window's
   * single timer, so they fire together in one synchronous pass instead of
   * being spread across independent per-instance jitter delays — the
   * "coalesce same-tick resync requests" behavior Story 5.2.1 asks for.
   *
   * Known limitation, intentionally left for a follow-up: `fire` here is
   * still the same opaque `() => void` used by the non-batching path, and
   * each instance's `fire` independently constructs and sends its own
   * `CurrentPaneRequest` deep inside `useTerminalFlowControl`/
   * `useTerminalStream` (outside Epic 5.2's file scope, which is limited to
   * this stagger coordinator plus the proto/server-side dispatch in
   * `connectrpc_websocket.go`). So today this coalesces *when* sibling
   * resyncs fire, not yet *how many wire messages* go out — turning a batch
   * into one actual `BatchedCurrentPaneRequest` send requires those hooks to
   * expose a non-side-effecting "build the request, don't send it" path that
   * this queue can collect into a single batched send. That wiring, and the
   * decision to default this flag on, are both deferred pending Epic 5.1's
   * compression benchmark numbers, per ADR-006 and requirements.md's
   * Unresolved Question #1 — not resolved by this story.
   */
  private scheduleBatched(instanceId: string, fire: () => void): void {
    if (this.batchTimer === null) {
      this.batchTimer = setTimeout(() => {
        const fires = Array.from(this.batchEntries.values());
        this.batchEntries.clear();
        this.batchTimer = null;
        for (const pending of fires) {
          this.entries.delete(pending.instanceId);
          pending.fire();
        }
      }, Math.random() * RESYNC_STAGGER_JITTER_MAX_MS);
    }
    const entry: StaggerEntry = { instanceId, fire, timer: this.batchTimer };
    this.entries.set(instanceId, entry);
    this.batchEntries.set(instanceId, entry);
    // Task 7.1.1.1 (Epic 7.1 observability) — batching-path counterpart to the
    // non-batching log in schedule() above: this.batchEntries.size is the
    // burst that will actually fire together in one synchronous pass once the
    // shared coalescing timer elapses.
    console.debug(`[resync-stagger] burst size=${this.batchEntries.size} instanceId=${instanceId} batched=true`);
  }

  private batchTimer: ReturnType<typeof setTimeout> | null = null;
  private batchEntries = new Map<string, StaggerEntry>();

  /** Cancels a single instance's pending entry, if any (e.g. re-scheduling,
   * or that instance unmounting while still queued). A batched entry's timer
   * is shared with its whole coalescing window, so it's only cleared once
   * every sibling in that window has also been removed — clearing one
   * instance's entry must never cancel its still-pending siblings' fire. */
  clear(instanceId: string): void {
    const existing = this.entries.get(instanceId);
    if (!existing) return;
    this.entries.delete(instanceId);
    const wasBatched = this.batchEntries.delete(instanceId);
    if (wasBatched) {
      // Only cancel the shared timer once every sibling sharing it has also
      // been cleared — otherwise the remaining siblings would never fire.
      if (this.batchEntries.size === 0) {
        clearTimeout(existing.timer);
        this.batchTimer = null;
      }
    } else {
      clearTimeout(existing.timer);
    }
  }

  /** Task 6.1.1.6 — cancels every pending entry, e.g. on SessionDetailView
   * unmount, so no stagger callback fires after the component is gone. */
  clearAll(): void {
    for (const entry of this.entries.values()) {
      clearTimeout(entry.timer);
    }
    this.entries.clear();
    this.batchEntries.clear();
    this.batchTimer = null;
  }
}

/**
 * Task 6.1.1.1/6.1.1.2 — builds a per-instance `scheduleResync` callback
 * factory, gated by the `terminal:resync-stagger` flag. Flag off returns
 * `undefined` for every instance, so `TerminalOutput`/`useVisibilityResync`
 * see no `scheduleResync` at all and fall back to their pre-Epic-6.1
 * synchronous-fire behavior (AC7 flag-off parity).
 *
 * `batchingEnabled` (Task 5.2.1.3, `terminal:resync-batching`, default off)
 * additionally coalesces same-tick entries onto one shared timer instead of
 * independent per-instance jitter timers — see `ResyncStaggerQueue`'s
 * constructor and `scheduleBatched` doc comments for exactly what this does
 * and does not yet cover, and `staggerCoordinator_should_SendNSeparateRequests_When_BatchingFlagOff`
 * for the flag-off parity this must never regress (AC6b).
 */
export function useResyncStaggerQueue(
  enabled: boolean,
  batchingEnabled: boolean = false,
): (instanceId: string) => ((fire: () => void, opts: { preempt: boolean }) => void) | undefined {
  const queueRef = useRef<ResyncStaggerQueue | null>(null);
  if (enabled && !queueRef.current) {
    queueRef.current = new ResyncStaggerQueue(batchingEnabled);
  }

  // `batchingEnabled` comes from `useFeatureFlag("terminal:resync-batching")`,
  // which can change while this component stays mounted (e.g. toggled live
  // from /settings/features) — the lazy construction above only reads it
  // once, at first-enable time. Keep the live queue's batching mode in sync
  // on every render where the flag value has changed, instead of silently
  // running with whatever `batchingEnabled` happened to be at construction.
  useEffect(() => {
    queueRef.current?.setBatchingEnabled(batchingEnabled);
  }, [batchingEnabled]);

  // Task 6.1.1.6 — clear every pending stagger timeout on unmount (and when
  // the flag flips off), so no queued resync fires after the component
  // holding the queue is gone.
  useEffect(() => {
    return () => {
      queueRef.current?.clearAll();
    };
  }, []);

  return useCallback(
    (instanceId: string) => {
      if (!enabled || !queueRef.current) return undefined;
      const queue = queueRef.current;
      return (fire: () => void, opts: { preempt: boolean }) => {
        queue.schedule(instanceId, fire, opts);
      };
    },
    [enabled],
  );
}

// Dynamically import TerminalOutput with SSR disabled (xterm.js requires browser environment)
const TerminalOutput = lazyComponent(
  () => import("./TerminalOutput").then((mod) => ({ default: mod.TerminalOutput })),
  {
    loading: () => (
      <div style={{ padding: "20px", textAlign: "center" }}>
        Loading terminal...
      </div>
    ),
  }
);

interface SessionDetailViewNavigation {
  onNext?: () => void;
  onPrevious?: () => void;
  showNavigation?: boolean;
  onApprovalResolved?: () => void;
  onDismissFromQueue?: () => void;
  queuePosition?: number;
  queueTotal?: number;
  nextSessionName?: string;
  previousSessionName?: string;
  onBack?: () => void;
  canGoBack?: boolean;
}

export interface SessionDetailViewProps extends SessionDetailViewNavigation {
  session: Session;
  allSessions: Session[];
  actions: ReturnType<typeof useSessionActions>;
  onClose: () => void;
  onFullscreenChange?: (isFullscreen: boolean) => void;
  onTabChange?: (tab: SessionDetailTab) => void;
  initialTab?: SessionDetailTab;
  /** When true, hides the title header and tab strip — caller (e.g. PaneHeader) owns those. */
  embedded?: boolean;
  /** Backlog item ID to display in right-side panel. If provided, shows BacklogItemPanel. */
  backlogItemId?: string;
  /** Resolved backlog-origin index entry for this session, if dispatched by backlog automation. Drives the header badge. */
  backlogEntry?: BacklogIndexEntry;
  /** Whether this is the focused pane. Defaults to true for callers that mount a single view. */
  isActive?: boolean;
  /** Window is the visible one. Defaults to true; no consumer until Tasks 3.1.1b/4.1.3b. */
  windowActive?: boolean;
  /** Review-queue dense layout only: compact header, ask panel, phone tray and an on-demand terminal. */
  queueDetail?: QueueDetailConfig;
}

// Terminal per the SessionStatus doc comment: "Session has been stopped
// (terminal state, cannot transition further)." Used to gate the Summary
// tab, which only has content once the session has ended.
function isSessionTerminal(status: SessionStatus): boolean {
  // PermanentlyFailed is terminal-like (session-retry-backoff): the retry
  // policy has given up for this episode, so the Summary tab's content is
  // just as final as a plain Stopped session's, until "Retry now" re-arms it.
  return status === SessionStatus.STOPPED || status === SessionStatus.PERMANENTLY_FAILED;
}

function getStatusLabel(status: SessionStatus): string {
  switch (status) {
    case SessionStatus.RUNNING: return "Running";
    case SessionStatus.READY: return "Ready";
    case SessionStatus.LOADING: return "Loading";
    case SessionStatus.PAUSED: return "Paused";
    case SessionStatus.NEEDS_APPROVAL: return "Needs Approval";
    case SessionStatus.CREATING: return "Creating";
    case SessionStatus.STOPPED: return "Stopped";
    case SessionStatus.PERMANENTLY_FAILED: return "Failed";
    default: return "Unknown";
  }
}

function getSessionTypeLabel(type: SessionType): string {
  switch (type) {
    case SessionType.DIRECTORY: return "Directory";
    case SessionType.NEW_WORKTREE: return "New Worktree";
    case SessionType.EXISTING_WORKTREE: return "Existing Worktree";
    default: return "Unknown";
  }
}

const POOL_PANE_BASE: React.CSSProperties = {
  position: "absolute",
  top: 0, left: 0, right: 0, bottom: 0,
};

export function SessionDetailView({
  session,
  allSessions,
  actions,
  onClose,
  onFullscreenChange,
  onTabChange,
  initialTab = "info",
  embedded = false,
  onNext,
  onPrevious,
  showNavigation = false,
  onApprovalResolved: _onApprovalResolved,
  onDismissFromQueue,
  queuePosition,
  queueTotal,
  nextSessionName,
  previousSessionName,
  onBack,
  canGoBack,
  backlogItemId,
  backlogEntry,
  isActive = true,
  windowActive = true,
  queueDetail,
}: SessionDetailViewProps) {
  const { measureEnabled, keysEnabled, pollMode } = useSessionDetailActivity({ isFocused: isActive, windowActive });
  // activeTabId is either a static SessionDetailTab or a shell tab id "shell:<shellId>"
  const [activeTabId, setActiveTabId] = useState<string>(initialTab);

  // Epic 6.1 (terminal:resync-stagger), Task 6.1.1.1/6.1.1.2 — per-view
  // stagger queue for this SessionDetailView's pooled TerminalOutput
  // instances. See ResyncStaggerQueue above for why this is scoped
  // per-instance rather than cross-session.
  const resyncStaggerEnabled = useFeatureFlag("terminal:resync-stagger");
  const resyncBatchingEnabled = useFeatureFlag("terminal:resync-batching");
  const getScheduleResync = useResyncStaggerQueue(resyncStaggerEnabled, resyncBatchingEnabled);

  // Reason text for a disabled tab, surfaced on tap since touch devices have no
  // hover to reveal the `title` attribute. Cleared after a few seconds or on next tap.
  const [disabledTabHint, setDisabledTabHint] = useState<string | null>(null);
  const disabledTabHintTimeoutRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const showDisabledTabHint = (reason: string) => {
    if (disabledTabHintTimeoutRef.current) clearTimeout(disabledTabHintTimeoutRef.current);
    setDisabledTabHint(reason);
    disabledTabHintTimeoutRef.current = setTimeout(() => setDisabledTabHint(null), 3000);
  };
  useEffect(() => () => {
    if (disabledTabHintTimeoutRef.current) clearTimeout(disabledTabHintTimeoutRef.current);
  }, []);

  // Sync active tab when the pane's controlled tab changes (e.g. PaneHeader tab click)
  useEffect(() => {
    setActiveTabId(initialTab);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialTab]);

  // Backward-compat alias for code that still references activeTab
  const activeTab = activeTabId as SessionDetailTab;

  // Trigger attribution (webhook-triggers Epic 7.4, AC6): resolve session.workflowId
  // to its Workflow row so we can show "Triggered by: {slug} ({trigger_type})" for
  // automated (non-"manual") trigger-created sessions, distinguishing them from a
  // plain @slug manually-invoked Workflow session.
  const { workflows: attributionWorkflows } = useWorkflows({ watch: false, pollMode });
  const triggerWorkflow = session.workflowId
    ? attributionWorkflows.find((w) => w.id === session.workflowId)
    : undefined;
  const isAutomatedTrigger = !!triggerWorkflow &&
    ["cron", "github_push", "webhook"].includes(triggerWorkflow.triggerType);

  // Restart lineage (context-compression, UX acceptance criterion #10): resolve
  // session.restartedFromSessionId against the live session list so the "Restarted
  // from:" row can link to the source session by title when it's still around, and
  // gracefully fall back to a plain, non-clickable "(no longer available)" label when
  // it's been archived/deleted since the restart — mirrors the trigger-attribution
  // lookup above.
  const restartSourceSession = session.restartedFromSessionId
    ? allSessions.find((s) => s.id === session.restartedFromSessionId)
    : undefined;

  // Shell tabs
  const { shells, spawnShell, stopShell, restartShell, deleteShell, updateShellStatus } = useShells(session.id);
  const [showNewShellDialog, setShowNewShellDialog] = useState(false);
  const { addNotification } = useNotifications();

  // Tell the notification deck which session is on screen so it can skip redundant non-pinned toasts.
  useEffect(() => markSessionViewed(session.id), [session.id]);

  // Attach the active session UUID to all OTel spans created while this view
  // is mounted, so traces are queryable by session. Cleared on unmount so
  // spans from unrelated pages do not carry a stale session UUID.
  useEffect(() => {
    setActiveSessionUUID(session.id);
    return () => {
      setActiveSessionUUID(null);
    };
  }, [session.id]);

  // The mobile toast deck docks directly under this tab row.
  const tabRowRef = useRef<HTMLDivElement>(null);
  usePublishStackTopOffset(tabRowRef, measureEnabled);

  // Vertical wheel -> horizontal scroll on the tab strip (needs a non-passive listener).
  useEffect(() => {
    const strip = tabRowRef.current?.querySelector<HTMLElement>('[role="tablist"]');
    if (!strip) return;
    const onWheel = (e: WheelEvent) => {
      if (e.deltaX !== 0 || strip.scrollWidth <= strip.clientWidth) return;
      e.preventDefault();
      strip.scrollLeft += e.deltaY;
    };
    strip.addEventListener("wheel", onWheel, { passive: false });
    return () => strip.removeEventListener("wheel", onWheel);
  }, []);

  // Fire a toast notification when a shell exits with a non-zero exit code.
  // Track which shell IDs we've already notified to avoid duplicate toasts.
  const notifiedShellExitsRef = useRef<Set<string>>(new Set());
  useEffect(() => {
    for (const shell of shells) {
      if (
        shell.status !== "running" &&
        shell.exitCode != null &&
        shell.exitCode !== 0 &&
        !notifiedShellExitsRef.current.has(shell.id)
      ) {
        notifiedShellExitsRef.current.add(shell.id);
        addNotification({
          sessionId: session.id,
          sessionName: session.title,
          message: `Shell "${shell.name || shell.command || "shell"}" exited with code ${shell.exitCode}`,
          priority: "medium",
          notificationType: "error",
        });
      }
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [shells]);
  const [isFullscreen, setIsFullscreen] = useState(false);
  const [copiedField, setCopiedField] = useState<string | null>(null);
  // The path is remembered with its session so a switch to another session never inherits it.
  const [filesSelection, setFilesSelection] = useState<{ sessionId: string; path: string | null }>(() => {
    // Only the focused pane opened on Files may adopt the global hash; others would fight over it.
    const hash = typeof window === "undefined" || !isActive || initialTab !== "files" ? "" : window.location.hash;
    const path = hash.startsWith("#file=") ? decodeURIComponent(hash.slice(6)) || null : null;
    return { sessionId: session.id, path };
  });
  // FilesTab mounts on first open (then stays mounted), so a hidden tab costs no listFiles/stat calls.
  const [filesOpenedFor, setFilesOpenedFor] = useState<string | null>(initialTab === "files" ? session.id : null);
  if (activeTab === "files" && filesOpenedFor !== session.id) setFilesOpenedFor(session.id);
  const filesTabMounted = filesOpenedFor === session.id;
  const filesSelectedPath = filesSelection.sessionId === session.id ? filesSelection.path : null;
  const setFilesSelectedPath = useCallback(
    (path: string | null) => setFilesSelection({ sessionId: session.id, path }),
    [session.id]
  );
  const [showWorkspaceSwitchModal, setShowWorkspaceSwitchModal] = useState(false);
  // The action sheet's own opener buttons unmount when the sheet closes, so
  // any modal launched from the sheet restores focus to the persistent
  // "More actions" button instead of the transient sheet item.
  const moreActionsButtonRef = useRef<HTMLButtonElement | null>(null);
  const workspaceSwitchTriggerRef = useRef<HTMLElement | null>(null);
  const tagEditorTriggerRef = useRef<HTMLElement | null>(null);
  const availablePrograms = useAvailablePrograms();
  const [isEditingProgram, setIsEditingProgram] = useState(false);
  const [programValue, setProgramValue] = useState(session.program || "");
  // Re-sync when server pushes an update (WatchSessions), but only while not actively editing.
  React.useEffect(() => {
    if (!isEditingProgram) setProgramValue(session.program || "");
  }, [session.program, isEditingProgram]);
  const [isEditingWorkingDir, setIsEditingWorkingDir] = useState(false);
  const [workingDirValue, setWorkingDirValue] = useState(session.workingDir || "");
  // Action sheet state
  const [actionSheetOpen, setActionSheetOpen] = useState(false);
  const [exportBundleOpen, setExportBundleOpen] = useState(false);
  const [showDeleteConfirm, setShowDeleteConfirm] = useState(false);
  const [showResumeModal, setShowResumeModal] = useState(false);
  const resumeTriggerRef = useRef<HTMLElement | null>(null);
  // Rename state
  const [showRenameModal, setShowRenameModal] = useState(false);
  const [renameValue, setRenameValue] = useState(session.title);
  const [renameError, setRenameError] = useState<string | null>(null);
  // Tag editor state
  const [showTagEditor, setShowTagEditor] = useState(false);
  const [showRestartConfirm, setShowRestartConfirm] = useState(false);
  const [showCheckpointModal, setShowCheckpointModal] = useState(false);
  const [checkpointLabel, setCheckpointLabel] = useState("");
  // Category/Tags inline editing state
  const [isEditingCategory, setIsEditingCategory] = useState(false);
  const [categoryValue, setCategoryValue] = useState(session.category || "");
  const [isEditingTags, setIsEditingTags] = useState(false);
  const [tagsInputValue, setTagsInputValue] = useState((session.tags ?? []).join(", "));
  // Launch command display state
  const [launchCmdExpanded, setLaunchCmdExpanded] = useState(false);
  const [copiedLaunchCmd, setCopiedLaunchCmd] = useState(false);

  // Measure click-to-render latency when the detail panel first mounts for a session
  useEffect(() => {
    if (typeof performance === "undefined") return;
    try {
      performance.measure("session:click-to-render", "session:click");
    } catch {
      // mark may be absent (e.g. deep-link navigation with no prior click)
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session.id]);

  // Terminal instance pool: keeps up to 8 session terminals alive (LRU, oldest first)
  // Pool entries are either session IDs or "shell:<shellId>" strings.
  const [pooledSessionIds, setPooledSessionIds] = useState<string[]>([]);
  // Pool ids whose session was hidden when it was current, so a pooled terminal stays
  // read-only while another session is in front (Story 5.3).
  const hiddenPoolIdsRef = useRef(new Set<string>());
  if (session.hidden) hiddenPoolIdsRef.current.add(session.id);
  else hiddenPoolIdsRef.current.delete(session.id);
  const [pooledMuxPaths, setPooledMuxPaths] = useState<string[]>([]);
  // Separate pool for shell PTY terminals, keyed by "shell:<shellId>"
  const [pooledShellKeys, setPooledShellKeys] = useState<string[]>([]);

  useEffect(() => {
    setPooledSessionIds(prev => {
      if (prev.includes(session.id)) return prev;
      const updated = [...prev, session.id];
      if (updated.length > 8) return updated.slice(-8);
      return updated;
    });
  }, [session.id]);

  useEffect(() => {
    const muxPath = session.externalMetadata?.muxSocketPath;
    if (!muxPath) return;
    setPooledMuxPaths(prev => {
      if (prev.includes(muxPath)) return prev;
      const updated = [...prev, muxPath];
      if (updated.length > 8) return updated.slice(-8);
      return updated;
    });
  }, [session.externalMetadata?.muxSocketPath]);

  // Add shell terminal to the pool when its tab becomes active
  useEffect(() => {
    if (!activeTabId.startsWith("shell:")) return;
    const shellKey = activeTabId; // already "shell:<shellId>"
    setPooledShellKeys(prev => {
      if (prev.includes(shellKey)) return prev;
      const updated = [...prev, shellKey];
      if (updated.length > 8) return updated.slice(-8);
      return updated;
    });
  }, [activeTabId]);

  // Notify parent of fullscreen state changes
  useEffect(() => {
    onFullscreenChange?.(isFullscreen);
  }, [isFullscreen, onFullscreenChange]);

  const cdpState = session.cdpState;
  const cdpStatus = cdpState?.status ?? CDPStatus.CDP_STATUS_UNSPECIFIED;
  const isBrowserAvailable = cdpStatus !== CDPStatus.CDP_STATUS_UNAVAILABLE && cdpStatus !== CDPStatus.CDP_STATUS_UNSPECIFIED;

  const tabs: { id: SessionDetailTab; label: string; icon: LucideIcon; disabled?: boolean }[] = [
    { id: "terminal", label: "Terminal", icon: Terminal },
    { id: "diff", label: "Diff", icon: GitCompare },
    { id: "vcs", label: "VCS", icon: GitBranch },
    { id: "files", label: "Files", icon: FolderOpen },
    { id: "logs", label: "Logs", icon: ScrollText },
    { id: "info", label: "Info", icon: Info },
    { id: "browser", label: "Browser", icon: Globe, disabled: !isBrowserAvailable },
    { id: "artifacts", label: "Artifacts", icon: Package },
    { id: "summary", label: "Summary", icon: FileText, disabled: !isSessionTerminal(session.status) },
  ];

  const handleTabChange = (tabId: string) => {
    setActiveTabId(tabId);
    // Only propagate static tabs to external callers
    if (!tabId.startsWith("shell:")) {
      onTabChange?.(tabId as SessionDetailTab);
    }
  };

  const handleOpenNewShellDialog = useCallback(() => setShowNewShellDialog(true), []);
  useShortcut("terminal.spawn-shell", {
    key: "t",
    modifiers: { ctrl: true },
    label: "Spawn new shell",
    context: "terminal",
    action: handleOpenNewShellDialog,
  }, keysEnabled);

  const handleSpawnShell = useCallback(async (params: { name?: string; command?: string; workingDir?: string }) => {
    const tab = await spawnShell(params);
    if (tab) {
      setShowNewShellDialog(false);
      handleTabChange(`shell:${tab.id}`);
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [spawnShell]);

  const handleCopy = (field: string, value: string) => {
    navigator.clipboard.writeText(value)
      .then(() => {
        setCopiedField(field);
        setTimeout(() => setCopiedField(null), 1500);
      })
      .catch((err) => {
        console.warn("[SessionDetailView] clipboard write failed", err);
      });
  };

  useReviewNavKeys(keysEnabled, {
    isFullscreen,
    setIsFullscreen,
    showNavigation,
    onNext,
    onPrevious,
    escapeEnabled: windowActive && isFullscreen,
  });

  function makeStringFieldEditor(
    editValue: string,
    originalValue: string,
    setValue: (v: string) => void,
    setEditing: (v: boolean) => void,
    updateFn: (v: string) => Promise<unknown>,
  ) {
    return {
      handleSave: async () => {
        if (editValue !== originalValue) await updateFn(editValue);
        setEditing(false);
      },
      handleCancel: () => {
        setValue(originalValue);
        setEditing(false);
      },
    };
  }

  const { handleSave: handleSaveProgram, handleCancel: handleCancelProgramEdit } =
    makeStringFieldEditor(
      programValue, session.program || "", setProgramValue, setIsEditingProgram,
      (v) => actions.update({ program: v }),
    );

  const { handleSave: handleSaveWorkingDir, handleCancel: handleCancelWorkingDirEdit } =
    makeStringFieldEditor(
      workingDirValue, session.workingDir || "", setWorkingDirValue, setIsEditingWorkingDir,
      (v) => actions.update({ workingDir: v }),
    );

  const { handleSave: handleSaveCategory, handleCancel: handleCancelCategoryEdit } =
    makeStringFieldEditor(
      categoryValue, session.category || "", setCategoryValue, setIsEditingCategory,
      (v) => actions.update({ category: v }),
    );

  const handleSaveTags = async () => {
    const newTags = tagsInputValue.split(",").map((t) => t.trim()).filter(Boolean);
    const current = session.tags ?? [];
    if (JSON.stringify(newTags) !== JSON.stringify(current)) {
      await actions.update({ tags: newTags });
    }
    setIsEditingTags(false);
  };

  const handleCancelTagsEdit = () => {
    setTagsInputValue((session.tags ?? []).join(", "));
    setIsEditingTags(false);
  };

  // Action sheet handlers
  const handlePauseResume = async (triggerEl: HTMLElement) => {
    if (session.status === SessionStatus.PAUSED) {
      // The action sheet's own opener buttons unmount when the sheet closes, so
      // fall back to the persistent "More actions" button in that case (see
      // tagEditorTriggerRef/workspaceSwitchTriggerRef below for the same pattern).
      resumeTriggerRef.current = actionSheetOpen
        ? moreActionsButtonRef.current
        : triggerEl;
      setActionSheetOpen(false);
      setShowResumeModal(true);
    } else {
      await actions.pause();
      setActionSheetOpen(false);
    }
  };

  const [isRetryingNow, setIsRetryingNow] = useState(false);
  const [retryError, setRetryError] = useState<string | null>(null);
  const terminalShowsRetry = useTerminalHardFailed(session.id);
  // retrySession resolves false on failure (archived, retry already in flight, internal error).
  const handleRetryNow = useCallback(async () => {
    setIsRetryingNow(true);
    setRetryError(null);
    try {
      if (!(await actions.retry())) setRetryError("Failed to retry session.");
    } finally {
      setIsRetryingNow(false);
    }
  }, [actions]);

  const handleResumeFromCrash = async () => {
    await actions.resumeFromCrash();
  };

  const handleDeleteClick = () => {
    if (session.status === SessionStatus.RUNNING || session.status === SessionStatus.NEEDS_APPROVAL) {
      setShowDeleteConfirm(true);
    } else {
      handleConfirmDelete();
    }
  };

  const handleConfirmDelete = async () => {
    setShowDeleteConfirm(false);
    setActionSheetOpen(false);
    await actions.delete();
    onClose();
  };

  const handleRenameSave = async () => {
    const trimmed = renameValue.trim();
    if (!trimmed) {
      setRenameError("Session name cannot be empty");
      return;
    }
    setRenameError(null);
    await actions.rename(trimmed);
    setShowRenameModal(false);
  };

  const containerRef = useRef<HTMLDivElement>(null);
  const queueView = useQueueDetailView(queueDetail, {
    sessionId: session.id, title: session.title, position: queuePosition ?? 0, total: queueTotal ?? 0,
    onClose, onMore: () => setActionSheetOpen(true), moreRef: moreActionsButtonRef, onPrevious, onNext, containerRef, activeTab,
  });

  return (
    <div ref={containerRef} className={`${styles.container} ${isFullscreen ? styles.fullscreen : ""}`}>
      {queueDetail && !embedded && queueView.header}
      {!queueDetail && !embedded && <div className={`${styles.header} ${isFullscreen ? styles.fullscreenMobileHeader : ""}`} data-testid="session-header" data-kb-hide="">
        <h2
          className={`${styles.title} ${isFullscreen ? styles.fullscreenMobileTitle : ""}`}
          title={session.title}
          data-testid="session-header-title"
        >
          {session.title}
          <span className={styles.statusBadge} data-testid="session-status-badge">
            {getStatusLabel(session.status)}
          </span>
          <BacklogOriginBadge entry={backlogEntry} compact />
        </h2>
        <ActionBar gap="sm" justify="end" scroll className={`${styles.headerActions} ${isFullscreen ? styles.fullscreenMobileHeaderActions : ""}`}>
          {/* Fullscreen — most used when viewing terminal/diff/vcs */}
          {(activeTab === "terminal" || activeTab === "diff" || activeTab === "vcs") && (
            <button
              className={styles.fullscreenButton}
              onClick={() => setIsFullscreen(!isFullscreen)}
              aria-label={isFullscreen ? "Exit fullscreen" : "Enter fullscreen"}
              title={isFullscreen ? "Exit fullscreen (Esc)" : "Enter fullscreen"}
            >{/* analytics-exempt */}
              {isFullscreen ? "⊗" : "⛶"}
            </button>
          )}
          {/* Back in history */}
          {canGoBack && onBack && (
            <button
              className={styles.navButton}
              onClick={onBack}
              aria-label="Go back to previous session"
              title="Back (previously visited)"
            >{/* analytics-exempt */}
              ↩
            </button>
          )}
          {/* Queue navigation — most used in review queue mode */}
          {showNavigation && (
            <>
              <div className={styles.navButtonWithLabel}>
                <button
                  className={styles.navButton}
                  onClick={onPrevious}
                  aria-label={previousSessionName ? `Previous session: ${previousSessionName}` : "Previous session"}
                  title={previousSessionName ? `Previous: ${previousSessionName} (Shift+←)` : "Previous session (Shift+←)"}
                >{/* analytics-exempt */}
                  ←
                </button>
                {previousSessionName && (
                  <span className={styles.navSessionLabel} aria-hidden="true">{previousSessionName}</span>
                )}
              </div>
              {queuePosition !== undefined && queuePosition > 0 && queueTotal !== undefined && queueTotal > 0 && (
                <span className={styles.queuePosition} aria-live="polite">
                  {queuePosition} of {queueTotal}
                </span>
              )}
              <div className={styles.navButtonWithLabel}>
                <button
                  className={styles.navButton}
                  onClick={onNext}
                  aria-label={nextSessionName ? `Next session: ${nextSessionName}` : "Next session"}
                  title={nextSessionName ? `Next: ${nextSessionName} (Shift+→)` : "Next session (Shift+→)"}
                >{/* analytics-exempt */}
                  →
                </button>
                {nextSessionName && (
                  <span className={styles.navSessionLabel} aria-hidden="true">{nextSessionName}</span>
                )}
              </div>
            </>
          )}
          {/* Dismiss from queue */}
          {onDismissFromQueue && (
            <button
              className={styles.navButton}
              onClick={onDismissFromQueue}
              aria-label="Clear from queue and advance"
              title="Clear from queue and advance to next"
            >{/* analytics-exempt */}
              ⏭
            </button>
          )}
          {/* Switch workspace — less frequent */}
          {session.instanceType !== InstanceType.EXTERNAL && (
            <button
              className={styles.switchWorkspaceButton}
              onClick={(event) => {
                workspaceSwitchTriggerRef.current = event.currentTarget;
                setShowWorkspaceSwitchModal(true);
              }}
              aria-label="Switch workspace"
              title="Switch branch, bookmark, or worktree"
            >{/* analytics-exempt */}
              ⎇ Switch
            </button>
          )}
          {/* More actions — opens action sheet */}
          <button
            ref={moreActionsButtonRef}
            className={styles.moreActionsButton}
            onClick={() => setActionSheetOpen(true)}
            aria-label="Session actions"
            data-testid="more-actions-button"
          >{/* analytics-exempt */}
            ⋯
          </button>
          {/* Close — conventional rightmost */}
          <button
            className={styles.closeButton}
            onClick={onClose}
            aria-label="Close"
          >{/* analytics-exempt */}
            ✕
          </button>
        </ActionBar>
      </div>}
      {queueView.askPanel}

      <div className={styles.tabsWrapper} ref={tabRowRef} data-kb-hide="" style={queueView.tabsHidden ? COLLAPSED_BAND_STYLE : undefined} data-testid={queueDetail ? "tab-band" : undefined}>
      <div
        className={`${styles.tabs} ${isFullscreen ? styles.fullscreenMobileTabs : ""}`}
        role="tablist"
        onKeyDown={(e) => {
          const currentIndex = tabs.findIndex((t) => t.id === activeTabId);
          if (e.key === "ArrowRight") {
            e.preventDefault();
            const nextIndex = (currentIndex + 1) % tabs.length;
            handleTabChange(tabs[nextIndex].id);
            const el = e.currentTarget.querySelectorAll('[role="tab"]')[nextIndex] as HTMLElement | undefined;
            el?.focus();
            el?.scrollIntoView({ block: "nearest", inline: "nearest" });
          } else if (e.key === "ArrowLeft") {
            e.preventDefault();
            const prevIndex = (currentIndex - 1 + tabs.length) % tabs.length;
            handleTabChange(tabs[prevIndex].id);
            const el = e.currentTarget.querySelectorAll('[role="tab"]')[prevIndex] as HTMLElement | undefined;
            el?.focus();
            el?.scrollIntoView({ block: "nearest", inline: "nearest" });
          }
        }}
      >
        {tabs.map((tab) => {
          const Icon = tab.icon;
          const disabledReason = tab.disabled && tab.id === "browser"
            ? "Browser passthrough requires Chrome or Chromium installed on the host"
            : tab.disabled && tab.id === "summary"
              ? "Summary is generated after the session ends."
              : undefined;
          return (
            <button
              key={tab.id}
              id={`tab-${tab.id}`}
              role="tab"
              aria-selected={activeTab === tab.id}
              aria-disabled={tab.disabled}
              aria-label={disabledReason ? `${tab.label}: ${disabledReason}` : undefined}
              className={`${styles.tab} ${activeTab === tab.id ? styles.active : ""} ${tab.disabled ? tabDisabled : ""}`}
              onClick={() => {
                if (tab.disabled) {
                  // title (hover) is unreachable on touch — surface the reason on tap instead.
                  if (disabledReason) showDisabledTabHint(disabledReason);
                  return;
                }
                handleTabChange(tab.id);
              }}
              title={disabledReason}
            >{/* analytics-exempt */}
              <span className={styles.tabIcon}><Icon size={16} /></span>
              <span className={styles.tabLabel}>{tab.label}</span>
            </button>
          );
        })}
        {/* Shell tabs */}
        {shells.map((shell) => {
          const shellTabId = `shell:${shell.id}`;
          return (
            <button
              key={shellTabId}
              id={`tab-${shellTabId}`}
              role="tab"
              aria-selected={activeTabId === shellTabId}
              className={`${styles.tab} ${activeTabId === shellTabId ? styles.active : ""}`}
              onClick={() => handleTabChange(shellTabId)}
            >{/* analytics-exempt */}
              <ShellTabLabel
                shell={shell}
                onStop={(id) => stopShell(id)}
                onRestart={(id) => restartShell(id)}
                onClose={async (id) => {
                  await deleteShell(id);
                  // If we were viewing this shell, go back to terminal tab
                  if (activeTabId === `shell:${id}`) {
                    handleTabChange("terminal");
                  }
                }}
              />
            </button>
          );
        })}
        {/* Add new shell button */}
        <button
          className={styles.tab}
          onClick={() => setShowNewShellDialog(true)}
          aria-label="Spawn new shell"
          title="Spawn new shell"
          style={{ padding: "0 8px", fontSize: "16px" }}
        >{/* analytics-exempt */}
          +
        </button>
      </div>
      <div className={styles.tabsFade} data-testid="tab-scroll-fade" aria-hidden="true" />
      {disabledTabHint && (
        <div
          className={styles.disabledTabHint}
          data-testid="disabled-tab-hint"
          role="status"
          aria-live="polite"
          onClick={() => setDisabledTabHint(null)}
        >
          {disabledTabHint}
        </div>
      )}
      </div>

      {/* Row wrapper so BacklogItemPanel (linked backlog item) stays visible beside
          whichever tab is active, not just the terminal tab. */}
      <div style={{ display: "flex", flexDirection: "row", flex: queueView.askFills ? "0 0 auto" : 1, minHeight: 0 }}>
      <div className={`${styles.content} ${isFullscreen ? styles.fullscreenContent : ""}`}>
        {/* Terminal tab: kept mounted but hidden via display:none to preserve xterm.js instances */}
        <div
          className={styles.tabContent}
          role="tabpanel"
          aria-labelledby="tab-terminal"
          aria-hidden={activeTab !== "terminal"}
          data-terminal-visible={activeTab === "terminal" && !queueView.askFills ? "" : undefined}
          style={{ display: activeTab === "terminal" && !queueView.askFills ? "flex" : "none" }}
        >
          <div style={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column" }}>
            {/* ApprovalPanel removed — approvals now handled in the global ApprovalDrawer in Header */}
            {session.instanceType !== InstanceType.EXTERNAL && !session.hidden && (
              <SessionInactiveNotice
                status={session.status}
                archived={session.archivedAt !== undefined}
                terminalReadOnly={session.terminalReadOnly}
                terminalShowsRetry={terminalShowsRetry}
                retryError={retryError}
                onRetryNow={handleRetryNow}
                retrying={isRetryingNow}
              />
            )}
            {session.instanceType === InstanceType.EXTERNAL && !session.externalMetadata?.muxSocketPath ? (
              <div className={styles.noTerminalPlaceholder}>
                <span className={styles.noTerminalIcon}>⛓️</span>
                <p className={styles.noTerminalText}>Terminal not available</p>
                <p className={styles.noTerminalSubtext}>
                  This session is running in an external terminal. Use Approve / Deny above to respond to pending requests.
                </p>
              </div>
            ) : session.instanceType === InstanceType.EXTERNAL && session.externalMetadata?.muxSocketPath ? (
              // External mux sessions cannot be paused; no overlay needed.
              <div style={{ position: 'relative', flex: 1, minHeight: 0 }}>
                {pooledMuxPaths.map(poolPath => (
                  <div
                    key={poolPath}
                    style={{
                      ...POOL_PANE_BASE,
                      visibility: poolPath === session.externalMetadata?.muxSocketPath ? "visible" : "hidden",
                      pointerEvents: poolPath === session.externalMetadata?.muxSocketPath ? "auto" : "none",
                    }}
                  >
                    <TerminalOutput
                      sessionId={poolPath}
                      baseUrl={getApiBaseUrl()}
                      isExternal={true}
                      tmuxSessionName={session.externalMetadata?.tmuxSessionName}
                      isVisible={poolPath === session.externalMetadata?.muxSocketPath}
                      windowActive={windowActive}
                      scheduleResync={getScheduleResync(poolPath)}
                    />
                  </div>
                ))}
              </div>
            ) : (
              <div style={{ position: 'relative', flex: 1, minHeight: 0 }}>
                {queueView.terminalGateOpen && pooledSessionIds.map(poolId => (
                  <div
                    key={poolId}
                    style={{
                      ...POOL_PANE_BASE,
                      visibility: poolId === session.id ? "visible" : "hidden",
                      pointerEvents: poolId === session.id ? "auto" : "none",
                    }}
                  >
                    <TerminalOutput
                      sessionId={poolId}
                      baseUrl={getApiBaseUrl()}
                      isVisible={poolId === session.id}
                      windowActive={windowActive}
                      scheduleResync={getScheduleResync(poolId)}
                      readOnly={hiddenPoolIdsRef.current.has(poolId)}
                      sessionStatus={poolId === session.id ? session.status : undefined}
                    />
                  </div>
                ))}
                {/* Paused overlay: sits above the pool (which stays mounted for keep-alive).
                    Only rendered for the current session when status is PAUSED. */}
                {session.status === SessionStatus.PAUSED && (
                  <div
                    className={pausedOverlay}
                    role="status"
                    aria-live="polite"
                    aria-label="Session is paused"
                  >
                    <span className={pausedOverlayIcon} aria-hidden="true">⏸</span>
                    <p className={pausedOverlayTitle}>This session is paused</p>
                    {session.pauseReason && (
                      <p className={pausedOverlayReason}>
                        {formatPauseReason(session.pauseReason)}
                      </p>
                    )}
                    <button
                      className={pausedOverlayButton}
                      onClick={(e) => {
                        e.stopPropagation();
                        handlePauseResume(e.currentTarget);
                      }}
                      aria-label="Resume this session"
                    >{/* analytics-exempt */}
                      ▶ Resume Session
                    </button>
                  </div>
                )}
                {/* Crashed overlay: the tmux pane exited abnormally (remain-on-exit
                    dead pane) and was detected by SessionHealthChecker. Distinct
                    from the paused overlay above — same layout, error palette. */}
                {session.status === SessionStatus.CRASHED && (
                  <div
                    className={pausedOverlay}
                    role="status"
                    aria-live="polite"
                    aria-label="Session has crashed"
                  >
                    <span className={crashedOverlayIcon} aria-hidden="true">⚠️</span>
                    <p className={pausedOverlayTitle}>This session has crashed</p>
                    {session.exitReason && (
                      <p className={pausedOverlayReason}>
                        {session.exitReason}
                      </p>
                    )}
                    <button
                      className={pausedOverlayButton}
                      onClick={(e) => {
                        e.stopPropagation();
                        handleResumeFromCrash();
                      }}
                      aria-label="Resume this session"
                    >{/* analytics-exempt */}
                      ▶ Resume Session
                    </button>
                  </div>
                )}
              </div>
            )}
          </div>
        </div>
        {/* Browser tab: always mounted (not conditionally rendered) so the noVNC RFB
            connection persists across tab switches. Visibility controlled via CSS,
            matching the TerminalOutput keep-alive pattern exactly. */}
        <div
          className={styles.tabContent}
          role="tabpanel"
          aria-labelledby="tab-browser"
          aria-hidden={activeTab !== "browser"}
          style={{ display: activeTab === "browser" ? undefined : 'none' }}
        >
          <BrowserTab
            key={session.id}
            sessionId={session.id}
            baseUrl={getApiBaseUrl()}
            isVisible={activeTab === "browser"}
            cdpState={cdpState}
          />
        </div>

        {/* Shell tab panels — each shell PTY terminal kept mounted but hidden */}
        {pooledShellKeys.map(shellKey => {
          const shellId = shellKey.replace(/^shell:/, "");
          const shell = shells.find(s => s.id === shellId);
          return (
            <div
              key={shellKey}
              className={styles.tabContent}
              role="tabpanel"
              aria-labelledby={`tab-${shellKey}`}
              aria-hidden={activeTabId !== shellKey}
              data-terminal-visible={activeTabId === shellKey ? "" : undefined}
              style={{ display: activeTabId === shellKey ? "flex" : "none", flexDirection: "column" }}
            >
              <TerminalOutput
                sessionId={session.id}
                baseUrl={getApiBaseUrl()}
                shellId={shellId}
                isVisible={activeTabId === shellKey}
                windowActive={windowActive}
                scheduleResync={getScheduleResync(shellKey)}
                readOnly={session.hidden}
                onShellStatusChange={(status, exitCode) => {
                  updateShellStatus(shellId, status, exitCode);
                }}
              />
              {shell && shell.status !== "running" && (
                <div style={{ padding: "8px 16px", fontSize: "13px", color: "var(--text-secondary)" }}>
                  Shell {shell.status === "stopped" ? "stopped" : "errored"}{shell.exitCode !== undefined ? ` (exit ${shell.exitCode})` : ""}.
                </div>
              )}
            </div>
          );
        })}

        {/* NewShellDialog portal */}
        {showNewShellDialog && (
          <NewShellDialog
            onSubmit={handleSpawnShell}
            onCancel={() => setShowNewShellDialog(false)}
            defaultWorkingDir={session.workingDir}
          />
        )}


        {activeTab === "diff" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-diff">
            <DiffViewer session={session} />
          </div>
        )}
        {activeTab === "vcs" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-vcs">
            <VcsPanel
              session={session}
              onNavigateToFile={(path) => {
                setFilesSelectedPath(path);
                handleTabChange("files");
              }}
              onBrowseFiles={() => handleTabChange("files")}
            />
          </div>
        )}
        <div
          className={styles.tabContent}
          role="tabpanel"
          aria-labelledby="tab-files"
          aria-hidden={activeTab !== "files"}
          data-active={activeTab === "files"}
        >
          {filesTabMounted && (
            <FilesTab
              key={session.id}
              sessionId={session.id}
              baseUrl={getApiBaseUrl()}
              initialSelectedPath={filesSelectedPath}
              onSelectedPathChange={setFilesSelectedPath}
              urlActive={isActive && activeTab === "files"}
              tabActive={activeTab === "files"}
              pollMode={pollMode}
              sessionRunning={session.status === SessionStatus.RUNNING}
              sessionName={session.title}
              onResumeSession={session.status === SessionStatus.PAUSED ? handlePauseResume : undefined}
            />
          )}
        </div>
        {activeTab === "logs" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-logs">
            <SessionLogsTab sessionId={session.id} />
          </div>
        )}
        {activeTab === "info" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-info">
            <div className={styles.infoGrid}>
              {/* Identity */}
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Instance ID:</span>
                <span className={styles.infoValue} style={{ fontFamily: 'monospace', fontSize: '0.9em' }}>
                  {session.id}
                  <button onClick={() => handleCopy('instanceId', session.id)} className={styles.editButton} title="Copy to clipboard">{/* analytics-exempt */}{copiedField === 'instanceId' ? '✓' : '📋'}</button>
                </span>
              </div>
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Status:</span>
                <span className={styles.infoValue}>{getStatusLabel(session.status)}</span>
              </div>
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Session Type:</span>
                <span className={styles.infoValue}>{getSessionTypeLabel(session.sessionType)}</span>
              </div>
              {session.instanceType === InstanceType.EXTERNAL && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Instance Type:</span>
                  <span className={styles.infoValue}>External</span>
                </div>
              )}
              {/* Restart lineage (context-compression UX AC#10) — only rendered when this
                  session was created via "Restart with summary"; gracefully degrades to
                  plain text (no dead link) when the source session is gone. */}
              {session.restartedFromSessionId && (
                <div className={styles.infoItem} data-testid="restarted-from-row">
                  <span className={styles.infoLabel}>Restarted from:</span>
                  <span className={styles.infoValue}>
                    {restartSourceSession ? (
                      <a
                        href={routes.sessionDetail(restartSourceSession.id)}
                        className={restartedFromLink}
                        data-testid="restarted-from-link"
                      >
                        ↗ {restartSourceSession.title}
                      </a>
                    ) : (
                      <span data-testid="restarted-from-unavailable">
                        {session.restartedFromSessionId} (no longer available)
                      </span>
                    )}
                  </span>
                </div>
              )}
              {/* Timestamps */}
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Created:</span>
                <span className={styles.infoValue}>
                  {session.createdAt ? new Date(Number(session.createdAt.seconds) * 1000).toLocaleString() : "N/A"}
                </span>
              </div>
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Updated:</span>
                <span className={styles.infoValue}>
                  {session.updatedAt ? new Date(Number(session.updatedAt.seconds) * 1000).toLocaleString() : "N/A"}
                </span>
              </div>
              {/* Location */}
              {session.branch && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Branch:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.branch}</span>
                </div>
              )}
              {session.path && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Workspace Path:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{session.path}</span>
                </div>
              )}
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Working Directory:</span>
                {isEditingWorkingDir ? (
                  <div className={styles.editContainer}>
                    <input
                      type="text"
                      value={workingDirValue}
                      onChange={(e) => setWorkingDirValue(e.target.value)}
                      onKeyDown={(e) => { if (e.key === "Enter") handleSaveWorkingDir(); else if (e.key === "Escape") handleCancelWorkingDirEdit(); }}
                      autoFocus
                      className={styles.editInput}
                      placeholder={session.path || ""}
                      style={{ fontFamily: 'monospace', minWidth: '20ch' }}
                    />
                    <button onClick={handleSaveWorkingDir} className={styles.saveButton}>{/* analytics-exempt */}✓</button>
                    <button onClick={handleCancelWorkingDirEdit} className={styles.cancelButton}>{/* analytics-exempt */}✕</button>
                  </div>
                ) : (
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>
                    {session.workingDir || <em style={{ opacity: 0.5 }}>{session.path}</em>}
                    <button
                      onClick={() => { setWorkingDirValue(session.workingDir || ""); setIsEditingWorkingDir(true); }}
                      className={styles.editButton}
                      title="Edit working directory"
                    >{/* analytics-exempt */}
                      ✏️
                    </button>
                  </span>
                )}
              </div>
              {/* Organization */}
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Category:</span>
                {isEditingCategory ? (
                  <div className={styles.editContainer}>
                    <input
                      type="text"
                      value={categoryValue}
                      onChange={(e) => setCategoryValue(e.target.value)}
                      onKeyDown={(e) => { if (e.key === "Enter") handleSaveCategory(); else if (e.key === "Escape") handleCancelCategoryEdit(); }}
                      autoFocus
                      className={styles.editInput}
                      placeholder="e.g. Work/Frontend"
                    />
                    <button onClick={handleSaveCategory} className={styles.saveButton}>{/* analytics-exempt */}✓</button>
                    <button onClick={handleCancelCategoryEdit} className={styles.cancelButton}>{/* analytics-exempt */}✕</button>
                  </div>
                ) : (
                  <span className={styles.infoValue}>
                    {session.category || <em style={{ opacity: 0.5 }}>None</em>}
                    <button
                      onClick={() => { setCategoryValue(session.category || ""); setIsEditingCategory(true); }}
                      className={styles.editButton}
                      title="Edit category"
                    >{/* analytics-exempt */}
                      ✏️
                    </button>
                  </span>
                )}
              </div>
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Tags:</span>
                {isEditingTags ? (
                  <div className={styles.editContainer}>
                    <input
                      type="text"
                      value={tagsInputValue}
                      onChange={(e) => setTagsInputValue(e.target.value)}
                      onKeyDown={(e) => { if (e.key === "Enter") handleSaveTags(); else if (e.key === "Escape") handleCancelTagsEdit(); }}
                      autoFocus
                      className={styles.editInput}
                      placeholder="tag1, tag2, tag3"
                    />
                    <button onClick={handleSaveTags} className={styles.saveButton}>{/* analytics-exempt */}✓</button>
                    <button onClick={handleCancelTagsEdit} className={styles.cancelButton}>{/* analytics-exempt */}✕</button>
                  </div>
                ) : (
                  <span className={styles.infoValue}>
                    {(session.tags ?? []).length > 0 ? (session.tags ?? []).join(", ") : <em style={{ opacity: 0.5 }}>None</em>}
                    <button
                      onClick={() => { setTagsInputValue((session.tags ?? []).join(", ")); setIsEditingTags(true); }}
                      className={styles.editButton}
                      title="Edit tags"
                    >{/* analytics-exempt */}
                      ✏️
                    </button>
                  </span>
                )}
              </div>
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Auto Yes:</span>
                <span className={styles.infoValue}>{session.autoYes ? "Enabled" : "Disabled"}</span>
              </div>
              {/* Program */}
              <div className={styles.infoItem}>
                <span className={styles.infoLabel}>Program:</span>
                {isEditingProgram ? (
                  <div className={styles.editContainer}>
                    <select
                      value={programValue}
                      onChange={(e) => setProgramValue(e.target.value)}
                      autoFocus
                      className={styles.editInput}
                    >
                      {availablePrograms.map((p) => (
                        <option key={p.value} value={p.value}>{p.label}</option>
                      ))}
                      {!isKnownProgram(programValue) && (
                        <option value={programValue}>Custom: {programValue}</option>
                      )}
                    </select>
                    <button onClick={handleSaveProgram} className={styles.saveButton}>{/* analytics-exempt */}✓</button>
                    <button onClick={handleCancelProgramEdit} className={styles.cancelButton}>{/* analytics-exempt */}✕</button>
                  </div>
                ) : (
                  <span className={styles.infoValue}>
                    {session.program ? getProgramDisplay(session.program) : <em style={{ opacity: 0.5 }}>None</em>}
                    <button
                      onClick={() => { setProgramValue(session.program || ""); setIsEditingProgram(true); }}
                      className={styles.editButton}
                      title="Edit program"
                    >{/* analytics-exempt */}
                      ✏️
                    </button>
                  </span>
                )}
              </div>
              <div className={styles.infoItem} style={{ alignItems: 'flex-start' }}>
                <span className={styles.infoLabel} style={{ paddingTop: '2px' }}>Launch Command:</span>
                <div style={{ flex: 1, minWidth: 0 }}>
                  {session.launchCommand ? (
                    <>
                      <pre style={{
                        fontFamily: 'monospace',
                        fontSize: '0.82em',
                        margin: 0,
                        padding: '6px 8px',
                        background: 'var(--terminal-background, #1a1a2e)',
                        color: 'var(--terminal-foreground, #e0e0e0)',
                        borderRadius: '4px',
                        overflowX: launchCmdExpanded ? 'auto' : 'hidden',
                        whiteSpace: launchCmdExpanded ? 'pre' : 'nowrap',
                        textOverflow: launchCmdExpanded ? 'clip' : 'ellipsis',
                        maxHeight: launchCmdExpanded ? '200px' : undefined,
                        overflowY: launchCmdExpanded ? 'auto' : undefined,
                        cursor: 'default',
                      }}>
                        {session.launchCommand}
                      </pre>
                      <div style={{ display: 'flex', gap: '8px', marginTop: '4px' }}>
                        <button
                          onClick={() => setLaunchCmdExpanded((v) => !v)}
                          className={styles.editButton}
                          title={launchCmdExpanded ? "Collapse" : "Expand full command"}
                          style={{ fontSize: '0.75em' }}
                        >{/* analytics-exempt */}
                          {launchCmdExpanded ? "▲ collapse" : "▼ expand"}
                        </button>
                        <button
                          onClick={() => {
                            navigator.clipboard.writeText(session.launchCommand)
                              .then(() => {
                                setCopiedLaunchCmd(true);
                                setTimeout(() => setCopiedLaunchCmd(false), 2000);
                              })
                              .catch((err) => {
                                console.warn("[SessionDetailView] clipboard write failed", err);
                              });
                          }}
                          className={styles.editButton}
                          title="Copy to clipboard"
                          style={{ fontSize: '0.75em' }}
                        >{/* analytics-exempt */}
                          {copiedLaunchCmd ? "✓ copied" : "⎘ copy"}
                        </button>
                      </div>
                    </>
                  ) : (
                    <em style={{ opacity: 0.5 }}>Not started yet</em>
                  )}
                </div>
              </div>
              {session.tmuxPrefix && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Tmux Prefix:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.tmuxPrefix}</span>
                </div>
              )}
              {/* Claude session */}
              {session.claudeSession?.sessionId && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Claude Conversation UUID:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace', fontSize: '0.9em' }}>
                    {session.claudeSession.sessionId}
                    <button onClick={() => handleCopy('claudeUuid', session.claudeSession?.sessionId ?? '')} className={styles.editButton} title="Copy to clipboard">{/* analytics-exempt */}{copiedField === 'claudeUuid' ? '✓' : '📋'}</button>
                  </span>
                </div>
              )}
              {session.claudeSession?.projectName && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Claude Project:</span>
                  <span className={styles.infoValue}>{session.claudeSession.projectName}</span>
                </div>
              )}
              {session.historyFilePath && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>History File:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all', fontSize: '0.85em' }}>{session.historyFilePath}</span>
                </div>
              )}
              {/* Git worktree */}
              {session.gitWorktree && (
                <>
                  {session.gitWorktree.gitStatusUnavailable && (
                    <div className={styles.infoItem} data-testid="git-status-unavailable">
                      <span className={styles.infoLabel}>Git status:</span>
                      <span className={styles.infoValue} title="The worktree's git directory is missing or unreadable; git status is retried with backoff.">⚠ unavailable (worktree broken)</span>
                    </div>
                  )}
                  {session.gitWorktree.repoPath && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Repo Path:</span>
                      <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{session.gitWorktree.repoPath}</span>
                    </div>
                  )}
                  {session.gitWorktree.worktreePath && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Worktree Path:</span>
                      <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{session.gitWorktree.worktreePath}</span>
                    </div>
                  )}
                  {session.gitWorktree.branchName && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Worktree Branch:</span>
                      <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.gitWorktree.branchName}</span>
                    </div>
                  )}
                  {session.gitWorktree.baseCommitSha && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Base Commit:</span>
                      <span className={styles.infoValue} style={{ fontFamily: 'monospace', fontSize: '0.85em' }}>
                        {session.gitWorktree.baseCommitSha}
                        <button onClick={() => handleCopy('baseCommit', session.gitWorktree?.baseCommitSha ?? '')} className={styles.editButton} title="Copy to clipboard">{/* analytics-exempt */}{copiedField === 'baseCommit' ? '✓' : '📋'}</button>
                      </span>
                    </div>
                  )}
                </>
              )}
              {/* Diff stats */}
              {session.diffStats && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Diff Stats:</span>
                  <span className={styles.infoValue}>
                    <span className={diffAdded}>+{session.diffStats.added}</span>
                    {" / "}
                    <span style={{ color: 'var(--color-error, #ef4444)' }}>-{session.diffStats.removed}</span>
                  </span>
                </div>
              )}
              {/* GitHub PR(s): the Pull requests list, or the legacy single link with the flag off */}
              <SessionPullRequestsSection session={session} />
              {session.githubOwner && session.githubRepo && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>GitHub Repo:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.githubOwner}/{session.githubRepo}</span>
                </div>
              )}
              {session.githubSourceRef && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Source Ref:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.githubSourceRef}</span>
                </div>
              )}
              {(session.githubApprovedCount > 0 || session.githubChangesReqCount > 0) && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Reviews:</span>
                  <span className={styles.infoValue}>
                    {session.githubApprovedCount > 0 && <span className={diffAdded}>{session.githubApprovedCount} approved</span>}
                    {session.githubApprovedCount > 0 && session.githubChangesReqCount > 0 && " · "}
                    {session.githubChangesReqCount > 0 && <span style={{ color: 'var(--color-error, #ef4444)' }}>{session.githubChangesReqCount} changes requested</span>}
                  </span>
                </div>
              )}
              {session.githubCheckConclusion && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>CI Status:</span>
                  <span className={styles.infoValue}>{session.githubCheckConclusion}</span>
                </div>
              )}
              {session.clonedRepoPath && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Cloned Repo:</span>
                  <span className={styles.infoValue} style={{ fontFamily: 'monospace', wordBreak: 'break-all' }}>{session.clonedRepoPath}</span>
                </div>
              )}
              {/* External session metadata */}
              {session.instanceType === InstanceType.EXTERNAL && session.externalMetadata && (
                <>
                  {session.externalMetadata.sourceTerminal && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Source Terminal:</span>
                      <span className={styles.infoValue}>{session.externalMetadata.sourceTerminal}</span>
                    </div>
                  )}
                  {session.externalMetadata.muxEnabled && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Mux Enabled:</span>
                      <span className={styles.infoValue}>Yes</span>
                    </div>
                  )}
                  {session.externalMetadata.tmuxSessionName && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Tmux Session:</span>
                      <span className={styles.infoValue} style={{ fontFamily: 'monospace' }}>{session.externalMetadata.tmuxSessionName}</span>
                    </div>
                  )}
                </>
              )}
              {/* Launch prompt — passed as command-line arg to the program */}
              {session.prompt && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Launch Prompt:</span>
                  <span className={styles.infoValue}>{session.prompt}</span>
                </div>
              )}
              {/* Terminal prompt — injected as keystrokes once the agent reached ready state */}
              {session.initialPrompt && (
                <div className={styles.infoItem}>
                  <span className={styles.infoLabel}>Terminal Prompt:</span>
                  <span className={styles.infoValue} style={{ whiteSpace: "pre-wrap", fontFamily: "monospace", fontSize: "0.85em" }}>
                    {session.initialPrompt}
                  </span>
                </div>
              )}
              {/* Workflow metadata */}
              {session.workflowId && (
                <div className={styles.workflowSection} data-testid="workflow-metadata-section">
                  {isAutomatedTrigger && triggerWorkflow && (
                    <div className={styles.infoItem}>
                      <span className={styles.infoLabel}>Trigger:</span>
                      <a
                        className={attributionBadge}
                        href="/triggers"
                        data-testid="trigger-attribution-badge"
                        aria-label={`Triggered by ${triggerWorkflow.slug} (${triggerWorkflow.triggerType}) — view in Triggers`}
                      >
                        Triggered by: {triggerWorkflow.slug} ({triggerWorkflow.triggerType})
                      </a>
                    </div>
                  )}
                  <div className={styles.infoItem}>
                    <span className={styles.infoLabel}>Workflow:</span>
                    <span className={styles.infoValue}>
                      {session.workflowName || session.workflowId}
                    </span>
                  </div>
                  <div className={styles.infoItem}>
                    <span className={styles.infoLabel}>Workflow ID:</span>
                    <span className={styles.infoValue} style={{ fontFamily: "monospace", fontSize: "0.85em" }}>
                      {session.workflowId}
                      <button onClick={() => handleCopy("workflowId", session.workflowId)} className={styles.editButton} title="Copy to clipboard">{/* analytics-exempt */}
                        {copiedField === "workflowId" ? "✓" : "📋"}
                      </button>
                    </span>
                  </div>
                </div>
              )}
            </div>
            {/* Goal & Task panel — shown when a goal has been set via MCP */}
            {session.goal?.goalText && (
              <GoalPanel goal={session.goal} />
            )}
            <NotePanel
              note={session.note ?? ""}
              onSave={async (v) => {
                // actions.update resolves to null (never rejects) on RPC failure — NotePanel's
                // save-error UI (aria-live assertive message, textarea preserved) only fires on
                // a rejected promise, so a null result must be converted into a throw here.
                const result = await actions.update({ note: v });
                if (!result) throw new Error("Failed to save note");
              }}
            />
            {/* Durable guidance requests scoped to this session (AC3) — same
                shared component also embedded in BacklogItemDetail and
                TriageReviewPanel. */}
            <GuidanceRequestPanel scope="session" scopeKey={session.id} onOpenSession={() => handleTabChange("terminal")} />
            {/* Other sessions sharing this workspace — shown when peers exist */}
            <WorkspacePeersPanel session={session} />
            {/* Restart-handoff summary record (Story 3.3.1) — always rendered,
                explicit empty state when no HandoffSummary row exists yet. */}
            <HandoffSummarySection sessionId={session.id} />
            <ProviderCapacityBadge sessionId={session.id} />
          </div>
        )}
        {activeTab === "artifacts" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-artifacts">
            <ArtifactsTab session={session} />
          </div>
        )}
        {activeTab === "summary" && (
          <div className={styles.tabContent} role="tabpanel" aria-labelledby="tab-summary">
            <SessionSummaryPanel sessionId={session.id} />
            <RetryHistoryList history={session.retryHistory} />
          </div>
        )}
      </div>

      {/* BacklogItemPanel — collapsible sidebar showing the linked backlog item;
          a sibling of `content` (not nested in one tab) so it's visible on every tab. */}
      {backlogItemId && (
        <BacklogItemPanel
          backlogItemId={backlogItemId}
          sessionId={session.id}
        />
      )}
      </div>
      {queueView.tray}

      {exportBundleOpen && (
        <ExportBundleModal
          open={exportBundleOpen}
          onOpenChange={setExportBundleOpen}
          sessionId={session.id}
          sessionTitle={session.title}
          repoPath={session.path}
        />
      )}

      {/* Workspace Switch Modal */}
      {showWorkspaceSwitchModal && (
        <WorkspaceSwitchModal
          sessionId={session.id}
          sessionName={session.title}
          baseUrl={getApiBaseUrl()}
          onClose={() => setShowWorkspaceSwitchModal(false)}
          onSwitched={() => {
            // The session will be updated via the event bus
            setShowWorkspaceSwitchModal(false);
          }}
          triggerRef={workspaceSwitchTriggerRef}
        />
      )}

      {/* Action Sheet — Radix Dialog with bottom-sheet behavior on mobile via globals.css */}
      <Modal open={actionSheetOpen} onOpenChange={setActionSheetOpen}>
        <ModalContent fallbackTitle={session.title} data-testid="action-sheet">
          <ModalTitle>{session.title}</ModalTitle>
          <div className={styles.actionSheet}>
            {/* Pause/Resume — hide for external sessions */}
            {session.instanceType !== InstanceType.EXTERNAL && (
              <button
                className={styles.actionSheetItem}
                onClick={(e) => handlePauseResume(e.currentTarget)}
                data-testid="action-pause"
              >{/* analytics-exempt */}
                {session.status === SessionStatus.PAUSED ? '▶ Resume' : '⏸ Pause'}
              </button>
            )}
            <button
              className={styles.actionSheetItem}
              onClick={() => { setActionSheetOpen(false); setRenameValue(session.title); setShowRenameModal(true); }}
              data-testid="action-rename"
            >{/* analytics-exempt */}
              ✏️ Rename
            </button>
            <button
              className={styles.actionSheetItem}
              onClick={() => {
                setActionSheetOpen(false);
                tagEditorTriggerRef.current = moreActionsButtonRef.current;
                setShowTagEditor(true);
              }}
              data-testid="action-edit-tags"
            >{/* analytics-exempt */}
              🏷 Edit Tags
            </button>
            {session.instanceType !== InstanceType.EXTERNAL && (
              <button
                className={styles.actionSheetItem}
                onClick={() => { setActionSheetOpen(false); setCheckpointLabel(""); setShowCheckpointModal(true); }}
                data-testid="action-checkpoint"
              >{/* analytics-exempt */}
                📸 Create Checkpoint
              </button>
            )}
            {/* Switch workspace */}
            {session.instanceType !== InstanceType.EXTERNAL && (
              <button
                className={styles.actionSheetItem}
                onClick={() => {
                  setActionSheetOpen(false);
                  workspaceSwitchTriggerRef.current = moreActionsButtonRef.current;
                  setShowWorkspaceSwitchModal(true);
                }}
              >{/* analytics-exempt */}
                ⎇ Switch Workspace
              </button>
            )}
            {session.instanceType !== InstanceType.EXTERNAL && (
              <button
                className={styles.actionSheetItem}
                onClick={() => { setActionSheetOpen(false); setShowRestartConfirm(true); }}
                data-testid="action-restart"
              >{/* analytics-exempt */}
                🔄 Restart
              </button>
            )}
            <button
              className={styles.actionSheetItem}
              onClick={() => { setActionSheetOpen(false); setShowNewShellDialog(true); }}
              data-testid="action-spawn-shell"
            >{/* analytics-exempt */}
              &gt;_ Spawn new shell
            </button>
            <button
              className={styles.actionSheetItem}
              onClick={() => { setActionSheetOpen(false); setExportBundleOpen(true); }}
              data-testid="export-diagnostics-action"
            >{/* analytics-exempt */}
              📦 Export Diagnostics
            </button>
            <hr className={styles.actionDivider} />
            <button
              className={`${styles.actionSheetItem} ${styles.actionSheetItemDestructive}`}
              onClick={handleDeleteClick}
              data-testid="action-delete"
            >{/* analytics-exempt */}
              🗑 Delete
            </button>
          </div>
        </ModalContent>
      </Modal>

      {/* Delete confirmation dialog */}
      <Modal open={showDeleteConfirm} onOpenChange={setShowDeleteConfirm}>
        <ModalContent fallbackTitle="Confirm delete" data-testid="delete-confirm-dialog">
          <ModalTitle>Delete session?</ModalTitle>
          <p style={{ color: 'var(--text-secondary)', marginBottom: '1rem' }}>
            This session is currently running. Stop and delete it?
          </p>
          <ModalFooter>
            <button
              className={styles.actionButton}
              onClick={() => setShowDeleteConfirm(false)}
            >{/* analytics-exempt */}
              Cancel
            </button>
            <button
              className={`${styles.actionButton} ${styles.actionButtonDanger}`}
              onClick={handleConfirmDelete}
              data-testid="delete-confirm"
            >{/* analytics-exempt */}
              Delete
            </button>
          </ModalFooter>
        </ModalContent>
      </Modal>

      {/* Rename modal */}
      <Modal open={showRenameModal} onOpenChange={setShowRenameModal}>
        <ModalContent fallbackTitle="Rename session">
          <ModalTitle>Rename session</ModalTitle>
          <input
            type="text"
            value={renameValue}
            onChange={(e) => { setRenameValue(e.target.value); setRenameError(null); }}
            onKeyDown={(e) => {
              if (e.key === 'Enter') handleRenameSave();
              else if (e.key === 'Escape') setShowRenameModal(false);
            }}
            autoFocus
            className={styles.editInput}
            data-testid="rename-input"
          />
          {renameError && (
            <p style={{ color: 'var(--error)', fontSize: '0.875rem', marginTop: '0.25rem' }}>{renameError}</p>
          )}
          <ModalFooter>
            <button className={styles.actionButton} onClick={() => setShowRenameModal(false)}>{/* analytics-exempt */}
              Cancel
            </button>
            <button
              className={`${styles.actionButton} ${styles.actionButtonSave}`}
              onClick={handleRenameSave}
              data-testid="rename-save"
            >{/* analytics-exempt */}
              Save
            </button>
          </ModalFooter>
        </ModalContent>
      </Modal>

      {/* Restart confirmation */}
      <Modal open={showRestartConfirm} onOpenChange={setShowRestartConfirm}>
        <ModalContent fallbackTitle="Restart session">
          <ModalTitle>Restart session?</ModalTitle>
          <p style={{ color: 'var(--text-secondary)', marginBottom: '1rem' }}>
            This will stop and restart the session process.
          </p>
          <ModalFooter>
            <button className={styles.actionButton} onClick={() => setShowRestartConfirm(false)}>{/* analytics-exempt */}
              Cancel
            </button>
            <button
              className={`${styles.actionButton} ${styles.actionButtonDanger}`}
              onClick={async () => { setShowRestartConfirm(false); await actions.restart(); }}
              data-testid="restart-confirm"
            >{/* analytics-exempt */}
              Restart
            </button>
          </ModalFooter>
        </ModalContent>
      </Modal>

      {/* Create checkpoint */}
      <Modal open={showCheckpointModal} onOpenChange={setShowCheckpointModal}>
        <ModalContent fallbackTitle="Create checkpoint">
          <ModalTitle>Create checkpoint</ModalTitle>
          <input
            type="text"
            value={checkpointLabel}
            onChange={(e) => setCheckpointLabel(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') { setShowCheckpointModal(false); actions.createCheckpoint(checkpointLabel.trim()); }
              else if (e.key === 'Escape') setShowCheckpointModal(false);
            }}
            placeholder="Optional label..."
            autoFocus
            className={styles.editInput}
            data-testid="checkpoint-input"
          />
          <ModalFooter>
            <button className={styles.actionButton} onClick={() => setShowCheckpointModal(false)}>{/* analytics-exempt */}
              Cancel
            </button>
            <button
              className={`${styles.actionButton} ${styles.actionButtonSave}`}
              onClick={() => { setShowCheckpointModal(false); actions.createCheckpoint(checkpointLabel.trim()); }}
              data-testid="checkpoint-save"
            >{/* analytics-exempt */}
              Save
            </button>
          </ModalFooter>
        </ModalContent>
      </Modal>

      {/* Tag editor */}
      {showTagEditor && (
        <TagEditor
          tags={session.tags || []}
          sessionTitle={session.title}
          onSave={(tags) => { actions.updateTags(tags); setShowTagEditor(false); }}
          onCancel={() => setShowTagEditor(false)}
          triggerRef={tagEditorTriggerRef}
        />
      )}

      {/* Resume session modal */}
      {showResumeModal && (
        <ResumeSessionModal
          session={session}
          sessions={allSessions}
          onConfirm={async (updates) => {
            await actions.resume({ title: updates.title, tags: updates.tags });
            setShowResumeModal(false);
          }}
          onCancel={() => setShowResumeModal(false)}
          triggerRef={resumeTriggerRef}
        />
      )}
    </div>
  );
}
