"use client";
// +feature: terminal-pre-sizing terminal-dimension-cache terminal-image-upload

import { useEffect, useRef, useCallback, useState, useMemo } from "react";
import { createPortal } from "react-dom";

import { CTRL_KEY_MAP, ALT_KEY_MAP, SHIFT_KEY_MAP } from "@/lib/terminal/modifierKeys";

import { useTerminalStream } from "@/lib/hooks/useTerminalStream";
import { useAnnounce } from "@/lib/hooks/useAnnounce";
import { useE2eInputDropTrigger } from "@/lib/hooks/useE2eInputDropTrigger";
import { useFileDrop } from "@/lib/hooks/useFileDrop";
import { usePublishDeckTopOffset } from "@/lib/hooks/usePublishStackTopOffset";
import { useVisibilityResync } from "./useVisibilityResync";
import { useBrowserLogStream } from "@/lib/hooks/useBrowserLogStream";
import { useHandedness } from "@/lib/hooks/useHandedness";
import { useSplitContainerSize } from "@/lib/hooks/useSplitContainerSize";
import type { ScrollGestureProps } from "./XtermTerminal";
import { usePooledTerminal, usePooledTerminalCallbacks } from "@/lib/terminal/TerminalPool";
import { getCellDimensions } from "@/lib/terminal/cellDimensions";
import type { SendResult } from "@/lib/terminal/mobileInput/types";
import { useMobileInputChrome } from "./useMobileInputChrome";
import * as poolStyles from "@/lib/terminal/TerminalPool.css";
import { clearTerminalConnectionStatus, setTerminalConnectionStatus, setTerminalHardFailed, type TerminalConnectionStatus } from "@/lib/terminal/terminalConnectionStatus";
import { InputDropBadge } from "./InputDropBadge";
import { ConnectionCountIndicator } from "./ConnectionCountIndicator";
import { useDropEpisodeCoalescer } from "./useDropEpisodeCoalescer";
import { TerminalStreamManager, type AppScrollbackFrame } from "@/lib/terminal/TerminalStreamManager";
import { ForwardEchoGuard } from "@/lib/terminal/ForwardEchoGuard";
import { useScrollLoadingPill } from "./useScrollLoadingPill";
import { useTerminalResizeHandler, useSessionConnectionBootstrap } from "./useTerminalSizing";
import { useBlockedToast } from "./useBlockedToast";
import { TerminalOutputFilter } from "./TerminalOutputFilter";
import { readBufferLines } from "@/lib/terminal/bufferFilter";
import { ScrollForwardOutcome, ScrollBlockedReason } from "@/gen/session/v1/events_pb";
import { ScrollLoadingPill } from "./ScrollLoadingPill";
import { ScrollSourceIndicator } from "./ScrollSourceIndicator";
import { createViewportSettle, createRafScheduler, DEFAULT_STABLE_FRAMES, DEFAULT_MAX_WAIT_MS } from "@/lib/terminal/viewportSettle";
import { mobileDebug } from "@/lib/terminal/mobileDebug";
import { toolbarPageAction, PAGE_UP_BYTES, PAGE_DOWN_BYTES, type ScrollMode, type ScrollOverride } from "@/lib/terminal/scrollRouting";
import { createNetPagesUpTracker, MIN_ROWS_FOR_OVERLAYS } from "@/lib/terminal/scrollPosition";
import { scrollSettings } from "@/lib/terminal/scrollOverride";
import { srOnly } from "@/components/ui/LiveRegion.css";
import { JumpToLatestMount } from "./JumpToLatestMount";
import type { JumpTerminal } from "./JumpToLatestButton";
import { ScrollHint, useScrollHint } from "./ScrollHint";
import { ScrollingPanel, ScrollModeChip, SCROLL_OPTIONS, shouldRenderPanelAsOverlay, useMisrouteCue } from "./ScrollingPanel";
import { useEffectiveScrollMode, useScrollSettings } from "@/lib/hooks/useEffectiveScrollMode";
import { useAnalytics } from "@/lib/contexts/AnalyticsContext";
import { ScrollbackPager } from "@/lib/terminal/scrollbackPager";
import { createTerminalLatencyProbe } from "@/lib/telemetry/terminalLatency";
import { marksForPane, selectToReady } from "@/lib/telemetry/selectToReady";
import { terminalInputTimer } from "@/lib/telemetry/terminalInputTiming";
import { useApprovalsContext } from "@/lib/contexts/ApprovalsContext";
import { useViewport } from "@/components/providers/ViewportProvider";
import { useInputModeOverride } from "@/lib/hooks/useInputModeOverride";
import { isSessionRetiredError, isWorktreeMissingError } from "@/lib/utils/backoff";
import { createClient } from "@connectrpc/connect";
import { getConnectTransport } from "@/lib/api/transport";
import { SessionService } from "@/gen/session/v1/session_pb";
import { SessionStatus } from "@/gen/session/v1/types_pb";
import "@/styles/touchRoot.css";
import * as styles from "./TerminalOutput.css";

interface TerminalOutputProps {
  sessionId: string;
  baseUrl: string;
  isExternal?: boolean;
  tmuxSessionName?: string; // For external sessions, the tmux session name
  isVisible?: boolean; // When provided, triggers fit+focus on visibility change
  /** False while the owning window is hidden (keep-alive); the terminal stays docked but skips fit/WebGL. Default true. */
  windowActive?: boolean;
  /** When set, routes the terminal stream to a custom shell PTY. */
  shellId?: string;
  /** Callback invoked when a ShellStatusUpdate is received for this shell. */
  onShellStatusChange?: (status: "running" | "stopped" | "error", exitCode?: number) => void;
  /**
   * Epic 6.1 (terminal:resync-stagger) — passed straight through to
   * `useVisibilityResync`'s identically-named param. When
   * `SessionDetailView.tsx` wires this in (flag on), it routes this
   * instance's visibility/focus-triggered resync through its per-view
   * stagger queue instead of firing immediately. Omitted (flag off)
   * preserves exact pre-Epic-6.1 behavior — see useVisibilityResync.ts.
   */
  scheduleResync?: (fire: () => void, opts: { preempt: boolean }) => void;
  /**
   * Hidden-session view (Story 5.3): xterm `disableStdin`, no Input or Resize
   * frames, no keyboard toolbar, paste or upload. The server enforces the same
   * rule (Story 5.1); this is the client half, never the guarantee.
   */
  readOnly?: boolean;
  /** Status of this terminal's session; returning to ACTIVE reconnects a refused terminal. */
  sessionStatus?: SessionStatus;
}

// Minimum dimensions considered "real" — anything smaller is a transient value
// from xterm.js before the CSS container has finished laying out. The first
// resize event often fires at e.g. 10x6 before layout is complete; caching or
// connecting at those dimensions produces a garbled terminal on the next view.

// Read-only view: a keypress announces "Read-only session" at most once per this window (design/ux.md Surface 12).
const READ_ONLY_HINT_INTERVAL_MS = 10_000;
/** Height of the extra-keys toolbar row, for the mobile input chrome budget. */
const MOBILE_TOOLBAR_PX = 44;
/** Below this width a mouse-driven pane collapses the toolbar and hides the key row by default. */
const NARROW_PANE_PX = 640;

// Story 2.3 — coalescing window for InputDropBadge drop episodes (design/ux.md §2.2).
const DROP_EPISODE_COALESCE_WINDOW_MS = 400;

// Matches XtermTerminal's assumed first scroll mode, so only real changes are reported.
const INITIAL_SCROLL_MODE: ScrollMode = { bufferType: "normal", mouseTrackingMode: "none" };

const SCROLL_PICKER_PANEL_ROWS = 10;
const SCROLL_FULL_PANEL_ROWS = 20;

/**
 * Story 1.4.3 — the exact toast copy for a BLOCKED outcome, keyed on
 * ScrollBlockedReason. Three distinct strings, not one generic "blocked"
 * catch-all (adversarial-review BLOCKER: a solo user on
 * PathLegacyPerConnection, which is unconditionally BLOCKED regardless of
 * actual viewer count, must never see the "another viewer is connected"
 * claim). Copy matches design/ux.md Surface 3 / plan.md Story 1.4.3 verbatim.
 */
function blockedToastCopy(reason: ScrollBlockedReason, program: string): string {
  const label = program || "this session";
  switch (reason) {
    case ScrollBlockedReason.UNSUPPORTED_STREAMING_PATH:
      return "Scroll-forwarding isn't available for this session yet";
    case ScrollBlockedReason.LEASE_CONTENTION:
      return "Still loading — try again in a moment";
    case ScrollBlockedReason.MULTIPLE_VIEWERS:
    case ScrollBlockedReason.SCROLL_BLOCKED_REASON_UNSPECIFIED:
    default:
      return `Can't browse ${label}'s history right now — another viewer is connected. Close other tabs or sessions viewing this session to enable it.`;
  }
}

export function TerminalOutput({ sessionId, baseUrl, isExternal = false, tmuxSessionName, isVisible, windowActive = true, shellId, onShellStatusChange, scheduleResync, sessionStatus, readOnly = false }: TerminalOutputProps) {
  const { track } = useAnalytics();
  const trackRef = useRef(track);
  trackRef.current = track;
  const lastOutputAtRef = useRef(0);
  const getMsSinceOutput = useCallback(() => (lastOutputAtRef.current ? Date.now() - lastOutputAtRef.current : Infinity), []);
  const [latencyProbe] = useState(() => createTerminalLatencyProbe({ track: (e) => trackRef.current(e) }));
  useEffect(() => terminalInputTimer.subscribe(sessionId, (s) => latencyProbe.noteInputSent(s)), [latencyProbe, sessionId]);
  const { announce } = useAnnounce();
  const { clearForSession, refresh: refreshApprovals, pendingCount } = useApprovalsContext();
  const { leftHanded, toggleHandedness } = useHandedness();
  const terminalContainerRef = useRef<HTMLDivElement>(null);
  const toolbarRef = useRef<HTMLDivElement>(null);
  const overflowRowRef = useRef<HTMLDivElement>(null);
  // Only the visible terminal in the current window anchors the phone deck; a background pane, or a
  // keep-alive background window's otherwise-"visible" pane, must not move it.
  usePublishDeckTopOffset(toolbarRef, windowActive && isVisible !== false, overflowRowRef);
  // Story 3 (Task 3.4) — anchor <div> the pooled terminal docks into. A
  // plain, otherwise-childless node (see TerminalPool.tsx's module doc
  // comment for why it must never receive JSX children of its own): the
  // pool imperatively appends/removes its host node here, which would race
  // with React's own reconciliation if this div had other React-managed
  // children.
  const dockRef = useRef<HTMLDivElement | null>(null);
  // Computed early (needs only props) so it's available to usePooledTerminal
  // below, which must itself run early -- see that hook's call site comment.
  const effectiveSessionId = isExternal && tmuxSessionName ? tmuxSessionName : sessionId;
  // Story 3 (Task 3.4/3.5) — replaces a locally-owned
  // `useRef<XtermTerminalHandle | null>(null)` + directly-rendered
  // `<XtermTerminal>`. Returns a stable ref into a pool-owned, possibly
  // already-warm Terminal instance that survives this component's own
  // remounts (e.g. a pane's assigned session changing -- see
  // TerminalPool.tsx's module doc comment for why that matters here).
  // isVisible defaults to visible (`!== false`) to match this file's other
  // isVisible-optional call sites (e.g. the loading overlay below).
  const { xtermRef, warmRef } = usePooledTerminal(effectiveSessionId, dockRef, isVisible !== false);
  // Track actual rendered pane dimensions via ResizeObserver. Fires after CSS layout
  // has constrained the container to its real pane width (not the full browser window).
  // Used to guard connect() and pre-sizing so we never send wrong dimensions in the handshake.
  const containerSize = useSplitContainerSize(terminalContainerRef);
  const [connectionAttempts, setConnectionAttempts] = useState(0);
  const [showReconnectButton, setShowReconnectButton] = useState(false);
  const [isWaitingForStableSize, setIsWaitingForStableSize] = useState(true);
  // Story 3 (Task 3.4) — a warm pool entry (already showing content from a
  // prior mount) skips the loading overlay entirely; only a genuinely cold
  // entry starts in the loading state. See PoolEntry.warmRef's doc comment.
  const [isLoadingInitialContent, setIsLoadingInitialContent] = useState(() => !warmRef.current);
  // The class names the entry state, not a snapshot: "snapshot_then_live" means a pool entry was reused (the stage name is
  // kept for dashboards and the termlat whitelist); "cold" is a fresh entry.
  const [selectMarks] = useState(() =>
    marksForPane(selectToReady, { sessionId, shellId }, warmRef.current ? "snapshot_then_live" : "cold"),
  );
  // Stream dropped before first output: the placeholder must not spin while it reconnects.
  const [droppedBeforeFirstOutput, setDroppedBeforeFirstOutput] = useState(false);
  const previousConnectionStateRef = useRef(false);
  const lastResizeRef = useRef<{ cols: number; rows: number } | null>(null);
  const refreshCountRef = useRef(0);
  const isMountedRef = useRef(true);
  // One-shot: set when a viewport settle triggers refit(); the single resize that fit produces bypasses the
  // server bounce hold (Story 2.1.5) and consumes it. Any later resize, e.g. an A->B->A oscillation, is held.
  const settleBypassPendingRef = useRef(false);
  const clearedAtRef = useRef<number | null>(null);
  const sizeStabilityTimeoutRef = useRef<NodeJS.Timeout | null>(null);
  const hasInitiatedConnectionRef = useRef(false);
  const hasCachedDimensionsRef = useRef(false);
  // Set to true when we switch sessions while connected; triggers connect() once disconnect completes
  const pendingConnectAfterDisconnectRef = useRef(false);

  // Story 3.2.1 — reconnecting banner state
  const hasEverConnectedRef = useRef(false);
  const bannerTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const [showReconnectBanner, setShowReconnectBanner] = useState(false);

  // Debounce timer for the approval re-fetch triggered by any keystroke (ADR-4)
  const refreshTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // TerminalStreamManager ref -- lazily initialized when terminal is available
  const streamManagerRef = useRef<TerminalStreamManager | null>(null);

  // Ref to hold sendFlowControl function (allows use in callbacks defined before useTerminalStream)
  const sendFlowControlRef = useRef<((paused: boolean, watermark?: number) => void) | null>(null);

  // Task 4.2.2 — Queue output during RESIZING state (Pitfall #2 / Race 3).
  // A snapshot arriving while the client is mid-resize writes bytes at the old column width.
  // Queuing output during resize prevents stale bytes from being written before the post-resize snapshot.
  const pendingOutputDuringResizeRef = useRef<string[]>([]);

  // Terminal loading metrics
  const metricsRef = useRef<{
    mountTime: number;
    firstResizeTime: number | null;
    sizeStableTime: number | null;
    connectionInitTime: number | null;
    connectedTime: number | null;
    firstOutputTime: number | null;
    resizeCount: number;
  }>({
    mountTime: performance.now(),
    firstResizeTime: null,
    sizeStableTime: null,
    connectionInitTime: null,
    connectedTime: null,
    firstOutputTime: null,
    resizeCount: 0,
  });

  // xterm.js preload moved to TerminalPoolProvider (Story 3) -- it's now the
  // sole mount point for <XtermTerminal>, so the preload only needs to run
  // once app-wide rather than per TerminalOutput mount.

  const logTerminalMetrics = useCallback(() => {
    const m = metricsRef.current;
    if (!m.firstOutputTime) return;

    const metrics = {
      totalLoadTime: m.firstOutputTime - m.mountTime,
      timeToFirstResize: m.firstResizeTime ? m.firstResizeTime - m.mountTime : null,
      timeToSizeStable: m.sizeStableTime ? m.sizeStableTime - m.mountTime : null,
      sizeStabilizationDuration: m.sizeStableTime && m.firstResizeTime ? m.sizeStableTime - m.firstResizeTime : null,
      timeToConnectionInit: m.connectionInitTime ? m.connectionInitTime - m.mountTime : null,
      timeToConnected: m.connectedTime ? m.connectedTime - m.mountTime : null,
      connectionDuration: m.connectedTime && m.connectionInitTime ? m.connectedTime - m.connectionInitTime : null,
      timeToFirstOutput: m.firstOutputTime - m.mountTime,
      resizeEventsBeforeStable: m.resizeCount,
      sessionId: isExternal ? tmuxSessionName : sessionId,
      isExternal,
    };

    console.log(`[TerminalMetrics] Terminal loaded in ${metrics.totalLoadTime.toFixed(0)}ms`, {
      breakdown: {
        sizeStabilization: `${metrics.sizeStabilizationDuration?.toFixed(0) || 'N/A'}ms (${metrics.resizeEventsBeforeStable} resizes)`,
        wsConnection: `${metrics.connectionDuration?.toFixed(0) || 'N/A'}ms`,
        totalLoad: `${metrics.totalLoadTime.toFixed(0)}ms`,
      },
      detailed: metrics,
    });

    if (typeof window !== 'undefined' && typeof window.performance?.mark === 'function') {
      try {
        performance.mark('terminal-loaded');
        performance.measure('terminal-load-time', { start: m.mountTime, end: m.firstOutputTime });
      } catch {
        // Ignore if performance API not fully supported
      }
    }
  }, [sessionId, tmuxSessionName, isExternal]);

  // Debug mode state
  const [debugMode, setDebugMode] = useState(() => {
    if (typeof window !== "undefined") {
      return localStorage.getItem("debug-terminal") === "true";
    }
    return false;
  });

  // Remote log streaming state — persisted in localStorage
  const [logStreamEnabled, setLogStreamEnabled] = useState(() => {
    if (typeof window !== "undefined") {
      return localStorage.getItem("stapler-squad-remote-debug") === "true";
    }
    return false;
  });

  // Sticky modifier keys — CTRL, ALT, SHIFT arm on first tap, fire+clear on the next key.
  // Mutually exclusive: arming one disarms the others.
  const [ctrlActive, setCtrlActive] = useState(false);
  const [altActive, setAltActive] = useState(false);
  const [ctrlKeysShown, setCtrlKeysShown] = useState(false);
  const [shiftActive, setShiftActive] = useState(false);

  // Transient paste error shown briefly when clipboard access is denied.
  const [pasteError, setPasteError] = useState<string | null>(null);
  const pasteErrorTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Multi-file upload state for the three-button toolbar picker.
  const cameraInputRef = useRef<HTMLInputElement>(null);
  const galleryInputRef = useRef<HTMLInputElement>(null);
  const filesInputRef = useRef<HTMLInputElement>(null);
  const [uploadingCount, setUploadingCount] = useState(0);
  const [uploadError, setUploadError] = useState<string | null>(null);
  const [uploadSuccess, setUploadSuccess] = useState<string | null>(null);
  const uploadErrorTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const uploadSuccessTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  // Mobile keyboard visibility — persisted in localStorage, scoped per session
  const keyboardStorageKey = `stapler-squad-mobile-keyboard-visible-${sessionId}`;
  // null = no explicit choice yet: the row then follows pane compactness (isKeyboardVisible below).
  const [keyboardChoice, setKeyboardChoice] = useState<boolean | null>(() => {
    if (typeof window === 'undefined') return null;
    try {
      const stored = localStorage.getItem(keyboardStorageKey);
      return stored === null ? null : stored === 'true';
    } catch {
      return null;
    }
  });

  // Mobile detection — use shared ViewportProvider hook for consistency
  const { isMobile, hasFinePointer } = useViewport();

  // User-overridable detection for a real mouse+keyboard attached to a phone/tablet —
  // see Settings > Appearance > Terminal Input Mode.
  const { inputModeOverride } = useInputModeOverride();
  // Narrow split panes only: phones and touch devices are always this narrow and need the key row.
  // Width 0 means "not measured yet".
  const paneIsNarrow =
    !isMobile && hasFinePointer && inputModeOverride !== 'touch' &&
    containerSize.width > 0 && containerSize.width < NARROW_PANE_PX;
  const compactToolbar =
    inputModeOverride === 'desktop' ||
    paneIsNarrow ||
    (inputModeOverride === 'auto' && isMobile && hasFinePointer);

  // The toolbar state the user last chose (stored; collapsed by default). A compact pane shows it
  // collapsed without touching this value or storage, so widening the pane restores it.
  const [toolbarChoice, setToolbarChoice] = useState(() => {
    if (typeof window === 'undefined') return false;
    try {
      return localStorage.getItem('stapler-squad-toolbar-expanded') === 'true';
    } catch {
      return false;
    }
  });
  // A toggle made while compact; dropped as soon as the pane's compactness changes.
  const [compactToolbarOverride, setCompactToolbarOverride] = useState<boolean | null>(null);
  useEffect(() => setCompactToolbarOverride(null), [compactToolbar]);
  const toolbarExpanded = compactToolbarOverride ?? (compactToolbar ? false : toolbarChoice);
  const [mobileOverflowOpen, setMobileOverflowOpen] = useState(false);

  // A compact pane's toggle stays local to that pane: it must not rewrite the shared setting wide panes read.
  const toggleToolbar = useCallback(() => {
    const next = !toolbarExpanded;
    setCompactToolbarOverride(compactToolbar ? next : null);
    // Only narrow-pane compactness is local; a desktop-mode override still persists the choice.
    if (paneIsNarrow) return;
    setToolbarChoice(next);
    try {
      localStorage.setItem('stapler-squad-toolbar-expanded', String(next));
    } catch {
      // localStorage unavailable — continue without persistence
    }
  }, [toolbarExpanded, compactToolbar, paneIsNarrow]);

  // With no stored choice the key row is a touch aid: shown for the Touch override or when no mouse is
  // attached; hidden when one is (any width) or under the Desktop override.
  const keyRowDefault = inputModeOverride === 'touch' || !(hasFinePointer || inputModeOverride === 'desktop');
  const isKeyboardVisible = keyboardChoice ?? keyRowDefault;
  const toggleMobileKeyboard = useCallback(() => {
    const next = !isKeyboardVisible;
    setKeyboardChoice(next);
    try {
      localStorage.setItem(keyboardStorageKey, String(next));
    } catch {
      // localStorage full or disabled — continue without persistence
    }
  }, [isKeyboardVisible, keyboardStorageKey]);

  // Dev tools panel — persisted in localStorage; collapsed by default
  const [devGroupOpen, setDevGroupOpen] = useState(() => {
    if (typeof window === 'undefined') return false;
    try {
      return localStorage.getItem('stapler-squad-dev-toolbar') === 'true';
    } catch {
      return false;
    }
  });
  const devToggleRef = useRef<HTMLButtonElement>(null);

  const handleDevGroupToggle = () => {
    const next = !devGroupOpen;
    track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "dev-panel", state: next ? "open" : "closed" } });
    setDevGroupOpen(next);
    try {
      localStorage.setItem('stapler-squad-dev-toolbar', next ? 'true' : 'false');
    } catch {
      // localStorage unavailable
    }
    if (!next) {
      setTimeout(() => devToggleRef.current?.focus(), 0);
    }
  };

  // Mouse tracking mode: "none" on mobile (enables xterm selection + touch scroll),
  // "any" on desktop (forwards mouse events to terminal app for vim/tmux mouse support).
  // User can toggle this via the ⌨️ toolbar to switch modes.
  const [mouseMode, setMouseMode] = useState<'none' | 'any'>('any');

  useEffect(() => {
    setMouseMode(isMobile ? 'none' : 'any');
  }, [isMobile]);

  const toggleMouseMode = useCallback(() => {
    setMouseMode(prev => prev === 'none' ? 'any' : 'none');
  }, []);


  // Recording state
  const [isRecording, setIsRecording] = useState(false);

  // Opt-in, display-only output filter: reads lines out of xterm's buffer and
  // renders its own list, so it never touches the stream or the buffer itself.
  const [filterOpen, setFilterOpen] = useState(false);
  const getFilterLines = useCallback(() => readBufferLines(xtermRef.current?.terminal), [xtermRef]);

  // The terminal chrome (tabs, header) always uses the dark VS Code-style
  // palette defined in terminalTokens (styles/theme.css.ts), independent of
  // the app's selectable UI theme. xterm.js must match that fixed palette —
  // deriving it from prefers-color-scheme instead caused the terminal canvas
  // to render solid white whenever the OS/browser preference was light while
  // the surrounding chrome stayed dark. (Story 3: the pooled <XtermTerminal>
  // itself now hardcodes theme="dark" directly -- see TerminalPool.tsx --
  // for the same reason; no local `theme` binding is needed here anymore.)

  // Paging state for on-demand scrollback loading (Task 2.3.1 / 2.3.2)
  const [scrollbackPager] = useState(() => new ScrollbackPager());

  // Story 1.4.0 — client-local mirror of TerminalStreamManager's altScreenActive,
  // read by the wheel listener and passed to useTerminalGestures as
  // isAltScreenActive. A ref (not state) since it's read from event-handler
  // closures, not rendered directly.
  const altScreenActiveRef = useRef(false);

  // Story 1.4.4 (Task 1.4.4b) — "no more app-forwarded history" flag, distinct
  // from the pager's hasMore: the tmux-native path owns that
  // exclusively and this feature never reads or writes it, so a plain-shell /
  // flag-off / non-Claude session's exhaustion behavior can't be affected even
  // indirectly through shared state (plan.md Story 1.4.4 Scope correction).
  const hasMoreAppScrollbackRef = useRef(true);

  // Story 1.4.2 — cached from the last AppScrollbackResponse.program this
  // session has seen (any outcome), so the loading pill can show a
  // program-specific label for a *subsequent* app-forwarded request within
  // the same session even though the program name itself only ever arrives
  // in the response, never known ahead of the request that triggers it.
  const lastKnownAppProgramRef = useRef<string | undefined>(undefined);

  // ---- Story 1.4.5 — scroll-forward loading pill state ----
  // Shared by BOTH the tmux-native paged-scrollback trigger and Story 1.4.0's
  // app-forwarded alt-screen triggers (design/ux.md Surface 1) — every
  // requestScrollback call site funnels through requestScrollbackWithPill
  // below so the pill can't drift out of sync with which trigger fired.
  const { pillState, clearScrollLoadingState, startScrollLoadingTimers } = useScrollLoadingPill();
  const [tooManyViewers, setTooManyViewers] = useState(false);

  // Task 1.4.5b — Cancel resets local fetch-in-flight state and clears the
  // pill without cancelling the in-flight server request (design/ux.md: a
  // late response is simply ignored once this state has been reset).
  const handleCancelScrollLoading = useCallback(() => {
    clearScrollLoadingState();
    scrollbackPager.release();
  }, [clearScrollLoadingState, scrollbackPager]);

  // ---- Story 1.4.2 — ScrollSourceIndicator banner state ----
  const [appScrollbackState, setAppScrollbackState] = useState<{ active: boolean; program: string }>({
    active: false,
    program: "",
  });
  // Ref mirror read by handleOutput (Task 1.4.2b) — kept out of handleOutput's
  // own dependency array so a banner mount/unmount can't recreate that
  // callback's identity, which useTerminalStream's connection effect depends
  // on (recreating it there would spuriously re-run connection setup).
  const appScrollbackActiveRef = useRef(false);
  useEffect(() => {
    appScrollbackActiveRef.current = appScrollbackState.active;
  }, [appScrollbackState.active]);

  // Distinguishes the redraw echo of our own scroll-forward from a genuine live
  // resume -- see ForwardEchoGuard's doc comment for why content, not timing.
  const [echoGuard] = useState(() => new ForwardEchoGuard());

  // ---- Story 1.4.3 — Blocked outcome toast state ----
  const { blockedToast, connectionPulse, showBlockedOutcome, dismissBlockedToast } = useBlockedToast();

  // ---- Story 1.4.4 — "No more history available" (AT_TOP) affordance state ----
  const [atTopVisible, setAtTopVisible] = useState(false);

  // Resets scrollback paging so a subsequent scroll-up re-fetches history fresh from
  // the server (which re-derives it width-agnostically via `tmux capture-pane -J`,
  // see handleScrollbackRequest in connectrpc_websocket.go) instead of assuming
  // whatever paging cursor was left over from before the terminal was last cleared.
  // Registered as TerminalStreamManager's onFullSnapshot callback below — the manager
  // itself owns detecting a full-pane replacement snapshot and clearing the xterm
  // buffer for it (ANSI_SNAPSHOT_PREFIX in TerminalStreamManager.ts); this only resets
  // the paging refs the manager doesn't know about.
  // Gesture-cancel / netPagesUp-reset trigger (ux.md S7/S9): bumped on every reconnect
  // and on every full-snapshot write.
  const [connectionEpoch, setConnectionEpoch] = useState(0);
  const bumpConnectionEpoch = useCallback(() => setConnectionEpoch((e) => e + 1), []);

  const resetScrollbackPaging = useCallback(() => {
    scrollbackPager.reset();
    hasMoreAppScrollbackRef.current = true;

    // A full-pane replacement snapshot (reconnect, resize resync) means any
    // forwarded-history state from before it is now stale — design/ux.md
    // Surface 2's edge case: "reconnection resets to the live tail... a stale
    // 'Viewing history' banner never survives a reconnect."
    clearScrollLoadingState();
    setAppScrollbackState({ active: false, program: "" });
    setAtTopVisible(false);
    setTooManyViewers(false);
    dismissBlockedToast();
    echoGuard.clear();
  }, [clearScrollLoadingState, dismissBlockedToast, echoGuard, scrollbackPager]);

  // Ref-mirror for handleAppScrollbackFrame (Story 1.4.1-1.4.4, defined further
  // below) — same temporal-dead-zone reason as notifyResyncOutputReceivedRef:
  // getOrCreateStreamManager registers it with the manager before the real
  // handler (which needs pill/banner/toast state declared later) exists.
  const handleAppScrollbackFrameRef = useRef<(frame: AppScrollbackFrame) => void>(() => {});

  // Proactively clears the terminal and resets scrollback paging before a resize RPC
  // is sent — used only by the resize triggers below (auto-fit and the manual Resize
  // button), so the screen goes blank immediately rather than showing stale,
  // differently-wrapped content for the ~100-400ms round trip until the server's
  // post-resize snapshot arrives and TerminalStreamManager clears it again anyway.
  const clearBufferBeforeResize = useCallback(() => {
    clearedAtRef.current = Date.now();
    mobileDebug.log("clear-before-resize", {});
    xtermRef.current?.clear();
    resetScrollbackPaging();
  }, [resetScrollbackPaging, xtermRef]);

  // Lazily create or get the TerminalStreamManager
  const getOrCreateStreamManager = useCallback((): TerminalStreamManager | null => {
    if (streamManagerRef.current) return streamManagerRef.current;

    const terminal = xtermRef.current?.terminal;
    if (!terminal) return null;

    const manager = new TerminalStreamManager(
      terminal,
      (paused, watermark) => sendFlowControlRef.current?.(paused, watermark)
    );

    // Detect + clear on a full-pane replacement snapshot (ANSI_SNAPSHOT_PREFIX) — the
    // single spot this is handled; every write() call site (live output, the RESIZING
    // queue flush) benefits without needing its own check.
    manager.setOnFullSnapshot((snapshot) => {
      // The echo of our own scroll-forward can arrive as a snapshot; it replaces nothing.
      const showingHistory = appScrollbackActiveRef.current || !hasMoreAppScrollbackRef.current;
      if (showingHistory && echoGuard.isSelfEcho(snapshot)) return;
      resetScrollbackPaging();
      bumpConnectionEpoch();
      if (clearedAtRef.current !== null) {
        mobileDebug.log("snapshot-after-clear", { elapsedMs: Date.now() - clearedAtRef.current });
        clearedAtRef.current = null;
      }
    });

    // Story 1.4.0 (Task 1.4.0a) — mirror the manager's altScreenActive locally
    // so the wheel listener / useTerminalGestures can read it synchronously.
    manager.setOnAltScreenChange((active) => {
      altScreenActiveRef.current = active;
    });

    // Story 1.4.1 (Task 1.4.1a) — route a captured AppScrollbackResponse frame
    // to this component's outcome-rendering logic, defined further below.
    // Indirected through a ref (same temporal-dead-zone reason as
    // notifyResyncOutputReceivedRef above handleOutput) since
    // handleAppScrollbackFrame is defined after getOrCreateStreamManager.
    manager.setOnAppScrollback((frame) => handleAppScrollbackFrameRef.current(frame));

    // Inject SerializeAddon so prependScrollbackBatch can serialize the current buffer
    // before clearing it (enables correct history order without losing live content).
    const serializeAddon = xtermRef.current?.serializeAddon;
    if (serializeAddon) {
      manager.setSerializeAddon(serializeAddon);
    }

    // Track first output for metrics and loading overlay
    manager.setOnFirstOutput(() => {
      if (metricsRef.current.firstOutputTime === null) {
        metricsRef.current.firstOutputTime = performance.now();
        logTerminalMetrics();
        const totalLoadTime = metricsRef.current.firstOutputTime - metricsRef.current.mountTime;
        track({ name: "session_attach", category: "performance", durationMs: totalLoadTime, labels: { phase: "attach" }, sessionId });
        const connectionDuration = metricsRef.current.connectedTime && metricsRef.current.connectionInitTime
          ? metricsRef.current.connectedTime - metricsRef.current.connectionInitTime
          : totalLoadTime;
        track({ name: "stream_terminal_first_byte", category: "performance", durationMs: connectionDuration, sessionId });
        setIsLoadingInitialContent(false);
        selectMarks.firstData();
        // Story 3 (Task 3.4) — mark this pool entry warm so a future
        // TerminalOutput remount for the same session skips the loading
        // overlay (see isLoadingInitialContent's lazy initializer above).
        warmRef.current = true;
      }
    });

    // Install debug monitoring (respects debug-terminal localStorage flag)
    manager.installDebugMonitor();

    streamManagerRef.current = manager;
    return manager;
  }, [logTerminalMetrics, sessionId, track, resetScrollbackPaging, bumpConnectionEpoch, xtermRef, warmRef, echoGuard, selectMarks]);

  const handleAppScrollbackFrame = useCallback((frame: AppScrollbackFrame) => {
    // Task 1.4.5b — the pill never persists past outcome delivery.
    clearScrollLoadingState();
    scrollbackPager.release();
    // An app-history answer means the server saw a single viewer again.
    setTooManyViewers(false);

    if (frame.program) {
      lastKnownAppProgramRef.current = frame.program;
    }

    switch (frame.outcome) {
      case ScrollForwardOutcome.DELIVERED: {
        const manager = getOrCreateStreamManager();
        if (manager && frame.content) {
          void manager.prependScrollbackBatch(frame.content);
        }
        appScrollbackActiveRef.current = true;
        setAppScrollbackState({ active: true, program: frame.program });
        dismissBlockedToast();
        echoGuard.record(frame.content);
        break;
      }
      case ScrollForwardOutcome.AT_TOP: {
        // Task 1.4.4b — a distinct flag from the pager's hasMore, which
        // this feature never reads or writes (plan.md Story 1.4.4's Scope
        // correction). Does NOT touch appScrollbackState — a banner already
        // showing stays up alongside this affordance (design/ux.md Surface
        // 2's "banner does not flicker off between pages" edge case).
        hasMoreAppScrollbackRef.current = false;
        setAtTopVisible(true);
        echoGuard.record(frame.content);
        break;
      }
      case ScrollForwardOutcome.NO_CAPABILITY:
        // Task 1.4.4a — defensive baseline: today's pre-existing silent
        // no-op, not a new user-facing affordance. Not reachable in practice
        // for a registered adapter (AppScrollGate refuses to attempt
        // forwarding first) but handled so an unhandled enum value can't crash.
        break;
      case ScrollForwardOutcome.BLOCKED:
      default:
        showBlockedOutcome(frame);
        break;
    }
  }, [clearScrollLoadingState, getOrCreateStreamManager, dismissBlockedToast, showBlockedOutcome, echoGuard, scrollbackPager]);

  useEffect(() => {
    handleAppScrollbackFrameRef.current = handleAppScrollbackFrame;
  }, [handleAppScrollbackFrame]);

  // Story 1.4.1 (Task 1.4.1a) — decode useTerminalStream's raw
  // AppScrollbackResponse fields and dispatch through TerminalStreamManager,
  // mirroring how handleOutput routes through manager.write().
  const handleAppScrollbackReceived = useCallback((
    content: string,
    outcome: ScrollForwardOutcome,
    program: string,
    forwardId: string,
    blockedReason: ScrollBlockedReason,
  ) => {
    const manager = getOrCreateStreamManager();
    manager?.handleAppScrollback({ content, outcome, program, forwardId, blockedReason });
  }, [getOrCreateStreamManager]);

  // Story 1.4.0 bug fix — see TerminalStreamManager.setAltScreenActive()'s
  // doc comment: a capture-pane-derived initial/resize snapshot can never
  // carry the DECSET 1049h marker, so this server-authoritative hint (not
  // content-scanning) is what lets a client connecting to an already
  // alt-screen-active session learn that state at all.
  const handleAltScreenActiveHint = useCallback((active: boolean) => {
    const manager = getOrCreateStreamManager();
    if (active) {
      manager?.setAltScreenActive();
    } else {
      manager?.setAltScreenInactive();
    }
  }, [getOrCreateStreamManager]);

  // Ref to track whether the initial scrollback has been written (Task 2.3.2)
  const isInitialScrollbackDoneRef = useRef(false);

  // Callback to write initial pane content to terminal.
  // Metadata guard removed (R2.7): all scrollback — both initial and historical —
  // is now allowed to proceed. Initial load calls writeInitialContent(); paged
  // loads (subsequent calls with metadata) call prependScrollbackBatch().
  const handleScrollbackReceived = useCallback(async (scrollback: string, metadata?: { hasMore: boolean; oldestSequence: number; newestSequence: number; totalLines: number; tooManyViewers?: boolean }) => {
    // Inline notice only while the latest scroll response carries the flag.
    setTooManyViewers(metadata?.tooManyViewers === true);
    // Task 1.4.5b — the pill never persists past outcome delivery, for any
    // outcome including the unchanged tmux-native path.
    clearScrollLoadingState();

    if (!xtermRef.current?.terminal) return;

    const manager = getOrCreateStreamManager();
    if (!manager) return;

    if (!isInitialScrollbackDoneRef.current) {
      // Initial load
      console.log(`[TerminalOutput] Writing initial scrollback: ${scrollback.length} bytes`);
      isInitialScrollbackDoneRef.current = true;
      await manager.writeInitialContent(scrollback);
      scrollbackPager.complete(metadata);
    } else {
      // Paged history load
      console.log(`[TerminalOutput] Writing paged scrollback: ${scrollback.length} bytes`);
      try {
        await manager.prependScrollbackBatch(scrollback);
        scrollbackPager.complete(metadata);
      } catch (err) {
        console.error('[TerminalOutput] prependScrollbackBatch failed:', err);
        scrollbackPager.release();
      }
    }

    setIsLoadingInitialContent(false);
  }, [getOrCreateStreamManager, clearScrollLoadingState, xtermRef, scrollbackPager]);

  // Ref to access current terminalState inside the handleOutput callback
  // (useCallback can't take terminalState as a dep without recreating on every state change)
  const terminalStateRef = useRef<string>('DISCONNECTED');

  // Ref-mirror for notifyResyncOutputReceived (Story 2.1.5, Task 2.1.5b). This
  // must be a ref rather than a direct useCallback dependency: handleOutput is
  // defined here and passed into useTerminalStream as `onOutput`, but
  // notifyResyncOutputReceived isn't available until useVisibilityResync is
  // called further below (which itself depends on useTerminalStream's return
  // values) — referencing it directly in this dependency array would be a
  // temporal-dead-zone error. Same ref-mirror idiom used throughout this file
  // (e.g. sendFlowControlRef) and in useTerminalStream.ts (connectRef).
  const notifyResyncOutputReceivedRef = useRef<(resyncId?: string) => void>(() => {});

  // Epic 3.1, Task 3.1.2.1 — shared between useTerminalStream (which forwards
  // it to useTerminalFlowControl, where both the visibility- and
  // resize-triggered resync paths register their resync_id) and this
  // component's own handleOutput below (which checks/clears membership on
  // each incoming TerminalOutput.resync_id). Lets either resync flow's stall
  // watchdog be reset when a match arrives on ANY tracked request, without
  // merging useVisibilityResync and useTerminalFlowControl into one hook.
  //
  // Task 3.1.2.4a — a plain `Set<string>` only records *membership*, not
  // *when* an ID was added, so a resync whose own response silently hangs
  // has no way to notice it's been outstanding too long if sibling resync
  // traffic keeps resetting the shared stall watchdog. Map<resyncId, addedAtMs>
  // keeps the same membership semantics (`.has`/`.delete` used by
  // handleOutput below are unchanged) while letting useVisibilityResync's
  // resetStallWatchdog (Task 3.1.2.4b) compute a specific ID's elapsed
  // outstanding time and escalate past a 2x-timeout ceiling instead of
  // resetting indefinitely.
  const outstandingResyncIdsRef = useRef<Map<string, number>>(new Map());

  // Ref-mirror for resetStallWatchdog (Epic 3.1, Task 3.1.2.2) — same
  // temporal-dead-zone reason as notifyResyncOutputReceivedRef above:
  // useVisibilityResync isn't called until after this handleOutput
  // definition and the useTerminalStream call that consumes it.
  const resetStallWatchdogRef = useRef<() => void>(() => {});

  // Callback to write output directly to terminal via TerminalStreamManager.
  // Task 4.2.2: Output is queued during RESIZING to prevent bytes at the old column width
  // from being written before the post-resize snapshot.
  const handleOutput = useCallback((output: string, resyncId?: string) => {
    if (!xtermRef.current) return;
    latencyProbe.noteOutput();
    lastOutputAtRef.current = Date.now();

    // Epic 3.1 (AC2) — if this output is the reply to a correlation-ID-
    // tagged resync request tracked via EITHER hook's resync flow (resize or
    // visibility/focus), clear it here and reconcile the visibility hook's
    // stall watchdog too, so a resize-triggered resync response doesn't
    // leave a concurrently-pending visibility resync looking stalled.
    if (resyncId && outstandingResyncIdsRef.current.has(resyncId)) {
      outstandingResyncIdsRef.current.delete(resyncId);
      resetStallWatchdogRef.current();
    }

    // Signal resync receipt regardless of whether this output is written
    // immediately or queued for post-resize flush — a concurrent resize
    // (plausible on backgrounded-tab wakeup) must not make a pending
    // visibility/focus resync look stalled just because its response
    // arrived while RESIZING.
    notifyResyncOutputReceivedRef.current(resyncId);

    // Task 1.4.2b — a normal (non-app-scrollback) output frame means the
    // server has resumed live streaming, i.e. the scroll lease was released —
    // the banner is cleared on such a frame, unless it's recognizable as the
    // redraw echo of our own last DELIVERED/AT_TOP forward -- see
    // ForwardEchoGuard's doc comment.
    if (appScrollbackActiveRef.current && !echoGuard.isSelfEcho(output)) {
      appScrollbackActiveRef.current = false;
      setAppScrollbackState({ active: false, program: "" });
    }

    if (terminalStateRef.current === 'RESIZING') {
      pendingOutputDuringResizeRef.current.push(output);
      return;
    }

    // TerminalStreamManager.write() itself detects a full-pane replacement snapshot
    // (ANSI_SNAPSHOT_PREFIX) and clears the buffer for it — see setOnFullSnapshot in
    // getOrCreateStreamManager above.
    const manager = getOrCreateStreamManager();
    if (manager) {
      manager.write(output);
    }
  }, [getOrCreateStreamManager, echoGuard, xtermRef, latencyProbe]);

  // Unified WebSocket streaming (effectiveSessionId computed near the top of
  // this component -- see usePooledTerminal's call site comment for why).

  // Stable callbacks
  const getTerminal = useCallback(() => xtermRef.current?.terminal || null, [xtermRef]);
  const handleStreamError = useCallback((err: Error) => {
    console.error(`Terminal stream error (${isExternal ? 'external' : 'managed'}):`, err);
    setConnectionAttempts((prev) => prev + 1);
    // A stream error (e.g. a malformed/aborted response while the initial
    // content fetch was in flight) doesn't necessarily flip isConnected —
    // Connect-Web's underlying WebSocket transport can stay nominally
    // connected even though this specific RPC stream errored out. Without
    // this, neither the wasConnected-&&-!isConnected disconnect handler nor
    // the connectionAttempts>=5 fallback (both further down this file) ever
    // fires for a lone error like this, leaving the user staring at an
    // infinite "Loading terminal content..." spinner with no path to the
    // reconnect banner/retry button. Clear it here too, same as the
    // disconnect branch does, so a single early error still surfaces a
    // recoverable state instead of a permanent stall.
    setIsLoadingInitialContent(false);
  }, [isExternal]);
  // Story 2.3 — InputDropBadge: dropped-keystroke count + a monotonic
  // per-episode sequence number (so two consecutive episodes with an
  // identical count still produce a distinct announcement, see
  // InputDropBadge.tsx's `episodeSeq` doc comment).
  const [dropEpisode, setDropEpisode] = useState({ count: 0, seq: 0 });
  const handleDropEpisodeFlush = useCallback((count: number) => {
    if (count <= 0) return; // design/ux.md §3.3 — defensive no-op
    setDropEpisode((prev) => ({ count, seq: prev.seq + 1 }));
  }, []);
  const reportDroppedInput = useDropEpisodeCoalescer(handleDropEpisodeFlush, DROP_EPISODE_COALESCE_WINDOW_MS);

  // Reproducing a real reconnect-race drop in Playwright proved impractical, so
  // the e2e server alone exposes a trigger that raises this badge.
  useE2eInputDropTrigger(reportDroppedInput);

  const { isConnected, error, sendInput, isInputChunking, resize, connect, disconnect, scrollbackLoaded, requestScrollback, sendFlowControl, startRecording, stopRecording, terminalState, isHardFailed, isServerUnreachable, handleManualReconnect: handleHookReconnect, requestFullResync, markResyncComplete, markPaneResponseReceived, visibilityResyncDecision, connectionCount } = useTerminalStream({
    baseUrl,
    sessionId: effectiveSessionId,
    shellId,
    onShellStatusChange,
    getTerminal,
    scrollbackLines: 1000,
    autoConnect: false,
    onError: handleStreamError,
    onScrollbackReceived: handleScrollbackReceived,
    onOutput: handleOutput,
    onAppScrollback: handleAppScrollbackReceived,
    onAltScreenActiveHint: handleAltScreenActiveHint,
    initialCols: lastResizeRef.current?.cols,
    initialRows: lastResizeRef.current?.rows,
    isExternal: isExternal,
    onInputDropped: reportDroppedInput,
    foreground: isVisible,
    outstandingResyncIdsRef,
    readOnly,
  });

  // Lightweight, single-purpose RPC client for the worktree-missing hard-fail
  // banner's "Retry now" button — mirrors the pattern used throughout this
  // codebase (e.g. useLogViewer.ts) for a one-off unary call, rather than
  // pulling in the full useSessionService hook (which sets up its own
  // session-list watch stream and Redux wiring — too heavy to instantiate
  // per open terminal pane).
  const retrySessionClientRef = useRef<ReturnType<typeof createClient<typeof SessionService>> | null>(null);
  if (!retrySessionClientRef.current) {
    retrySessionClientRef.current = createClient(SessionService, getConnectTransport({ baseUrl }));
  }
  const reconnectViaHook = useCallback(() => {
    bumpConnectionEpoch();
    handleHookReconnect();
  }, [bumpConnectionEpoch, handleHookReconnect]);
  // Only on the change into ACTIVE: a refusal while the status already reads ACTIVE must not loop.
  const lastSessionStatusRef = useRef(sessionStatus);
  useEffect(() => {
    if (sessionStatus === undefined) return;
    const previous = lastSessionStatusRef.current;
    lastSessionStatusRef.current = sessionStatus;
    if (previous === undefined || previous === sessionStatus || sessionStatus !== SessionStatus.ACTIVE) return;
    if (isHardFailed && isSessionRetiredError(error)) reconnectViaHook();
  }, [sessionStatus, isHardFailed, error, reconnectViaHook]);
  const [isRetryingSession, setIsRetryingSession] = useState(false);
  // Feeds the keep-alive "Connecting <title>..." placeholder (components/window/ConnectingPlaceholder).
  const connectionStatus: TerminalConnectionStatus = connectionAttempts >= 5
    ? "failed"
    : isLoadingInitialContent
      ? (droppedBeforeFirstOutput ? "unknown" : "connecting")
      : "connected";
  useEffect(() => {
    if (shellId || isExternal) return;
    setTerminalConnectionStatus(effectiveSessionId, connectionStatus, reconnectViaHook);
  }, [effectiveSessionId, connectionStatus, reconnectViaHook, shellId, isExternal]);
  useEffect(() => {
    if (shellId || isExternal) return;
    return () => clearTerminalConnectionStatus(effectiveSessionId);
  }, [effectiveSessionId, shellId, isExternal]);
  useEffect(() => {
    if (shellId || isExternal) return;
    setTerminalHardFailed(effectiveSessionId, isHardFailed);
    return () => setTerminalHardFailed(effectiveSessionId, false);
  }, [effectiveSessionId, isHardFailed, shellId, isExternal]);

  const handleRetryNow = useCallback(async () => {
    setIsRetryingSession(true);
    try {
      // Errors are surfaced to the user via the banner remaining visible
      // (a fresh connect attempt below will just fail again) — no separate
      // error UI needed for this action itself.
      await retrySessionClientRef.current?.retrySession({ id: effectiveSessionId });
    } finally {
      setIsRetryingSession(false);
      reconnectViaHook();
    }
  }, [effectiveSessionId, reconnectViaHook]);

  const { notifyResyncOutputReceived, resetStallWatchdog } = useVisibilityResync({
    sessionId: effectiveSessionId,
    // TerminalOutputProps.isVisible is optional (external callers may omit
    // it entirely); useVisibilityResync's isVisible is required since its
    // visibility-scoped resync gating (Task 6.1.1.3) needs a concrete
    // boolean, not undefined. Default to false — matching the "external
    // caller opted out of visibility awareness" behavior other isVisible
    // call sites in this component already fall back to (e.g. line ~1785's
    // `isVisible !== false` treats undefined as visible for rendering, but
    // for resync-gating purposes treating "unknown" as "not visible" is the
    // safer default: it defers resync-on-focus rather than risking one
    // firing for a caller that never intended to opt in).
    isVisible: isVisible ?? false,
    isConnected,
    terminalState,
    connect,
    disconnect,
    requestFullResync,
    visibilityResyncDecision,
    markResyncComplete,
    markPaneResponseReceived,
    setShowReconnectButton,
    setShowReconnectBanner,
    scheduleResync,
    outstandingResyncIdsRef,
    getMsSinceOutput,
  });
  useEffect(() => {
    notifyResyncOutputReceivedRef.current = notifyResyncOutputReceived;
  }, [notifyResyncOutputReceived]);
  useEffect(() => {
    resetStallWatchdogRef.current = resetStallWatchdog;
  }, [resetStallWatchdog]);

  // Sync terminalState into a ref so handleOutput can read it without recreating the callback.
  // Also flushes queued output when transitioning from RESIZING to STABLE (Task 4.2.2).
  useEffect(() => {
    const prevState = terminalStateRef.current;
    terminalStateRef.current = terminalState;

    if (prevState === 'RESIZING' && terminalState === 'STABLE') {
      const manager = streamManagerRef.current;
      if (manager) {
        const pending = pendingOutputDuringResizeRef.current.splice(0);
        // manager.write() itself detects and clears for a full-pane snapshot — see
        // setOnFullSnapshot in getOrCreateStreamManager above.
        for (const chunk of pending) {
          manager.write(chunk);
        }
        console.log(`[TerminalOutput] Flushed ${pending.length} pending output chunks after resize quiescence`);
      }
    }
  }, [terminalState]);

  // Remote browser log streaming for mobile debugging
  useBrowserLogStream({ enabled: logStreamEnabled, sessionId });

  // Update sendFlowControl ref when available + sync it into TerminalStreamManager
  useEffect(() => {
    sendFlowControlRef.current = sendFlowControl;
    if (streamManagerRef.current) {
      streamManagerRef.current.updateSendFlowControl(
        (paused, watermark) => sendFlowControlRef.current?.(paused, watermark)
      );
    }
  }, [sendFlowControl]);

  // Cleanup on unmount
  useEffect(() => {
    return () => {
      isMountedRef.current = false;

      if (pasteErrorTimerRef.current) {
        clearTimeout(pasteErrorTimerRef.current);
        pasteErrorTimerRef.current = null;
      }

      if (uploadErrorTimerRef.current) {
        clearTimeout(uploadErrorTimerRef.current);
        uploadErrorTimerRef.current = null;
      }

      if (uploadSuccessTimerRef.current) {
        clearTimeout(uploadSuccessTimerRef.current);
        uploadSuccessTimerRef.current = null;
      }

      if (sizeStabilityTimeoutRef.current) {
        clearTimeout(sizeStabilityTimeoutRef.current);
        sizeStabilityTimeoutRef.current = null;
      }

      if (bannerTimerRef.current) {
        clearTimeout(bannerTimerRef.current);
        bannerTimerRef.current = null;
      }

      // Cleanup TerminalStreamManager
      if (streamManagerRef.current) {
        streamManagerRef.current.cleanup();
        streamManagerRef.current = null;
      }

      disconnect();
    };
  }, [disconnect]);

  // Cancel the debounced approval refresh timer on unmount to prevent post-unmount calls
  useEffect(() => {
    return () => {
      if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current);
    };
  }, []);

  // TUI page-key estimate (declared early: every input path below can invalidate it).
  const [netPagesUp] = useState(createNetPagesUpTracker);

  // Delivers bytes to the session without touching the page-key estimate. Programmatic page
  // keys (drag, momentum, toolbar PgUp/PgDn, the jump button) use this directly; user input
  // goes through handleTerminalData, which also invalidates the estimate.
  const deliverTerminalData = useCallback((data: string): SendResult => {
    latencyProbe.noteInput();
    const result = sendInput(data);

    // Optimistic clear on Enter only — reduces false-positive flicker
    if (data === "\r") {
      clearForSession(sessionId);
      // clearForSession fires an eager refetch — skip the debounce timer for Enter
      // to avoid a second refetch 300ms later that would cause a flicker window
    } else {
      // Only debounce-refetch when there are pending approvals to update —
      // prevents RPC storm when holding keys across N open terminals
      if (pendingCount > 0) {
        if (refreshTimerRef.current) clearTimeout(refreshTimerRef.current);
        refreshTimerRef.current = setTimeout(() => void refreshApprovals(), 300);
      }
    }
    return result;
  }, [sendInput, latencyProbe, clearForSession, sessionId, refreshApprovals, pendingCount]);

  // User keystrokes and pastes move the app's own position, so the estimate no longer holds.
  const lastReadOnlyHintRef = useRef(0);
  const handleTerminalData = useCallback((data: string): SendResult => {
    if (readOnly) {
      const now = Date.now();
      if (now - lastReadOnlyHintRef.current >= READ_ONLY_HINT_INTERVAL_MS) {
        lastReadOnlyHintRef.current = now;
        announce("Read-only session", "polite", "terminal-read-only-hint");
      }
      return "dropped";
    }
    netPagesUp.invalidate("keystroke");
    return deliverTerminalData(data);
  }, [netPagesUp, deliverTerminalData, readOnly, announce]);

  // Scroll route shared by the toolbar PgUp/PgDn (and later the chip and jump button).
  // XtermTerminal reports the live mode upward only when it changes.
  const { override: scrollOverride, gestureScrollEnabled } = useScrollSettings();
  const [scrollMode, setScrollMode] = useState<ScrollMode>(INITIAL_SCROLL_MODE);
  const handleScrollModeChange = useCallback((next: ScrollMode) => {
    setScrollMode((prev) =>
      prev.bufferType === next.bufferType && prev.mouseTrackingMode === next.mouseTrackingMode ? prev : next,
    );
  }, []);
  const effectiveScroll = useEffectiveScrollMode(scrollMode, scrollOverride, gestureScrollEnabled);

  // Scrolling chip / picker / full panel (ux.md S6). Rows come from the terminal's own resize report.
  const [scrollPanel, setScrollPanel] = useState<"picker" | "full" | null>(null);
  const [terminalRows, setTerminalRows] = useState(0);
  // The xterm instance is created inside XtermTerminal's effect; the first resize report reveals it.
  const [jumpTerminal, setJumpTerminal] = useState<JumpTerminal | null>(null);
  const [gestureActive, setGestureActive] = useState(false);
  // Host-owned live region: the picker unmounts on select, so its own announcement would be lost.
  const [scrollAnnouncement, setScrollAnnouncement] = useState("");
  const scrollChipRef = useRef<HTMLButtonElement>(null);
  const misrouteCue = useMisrouteCue();
  const scrollHint = useScrollHint();
  const notifyScrollStart = scrollHint.notifyScrollStart;
  const markScrollHintSeen = scrollHint.markSeenOnPanelOpen;
  const getTouchSurface = useCallback(() => terminalContainerRef.current, []);
  const reportMisroute = misrouteCue.report;
  // Drag/momentum page keys keep the estimate current instead of invalidating it.
  const handlePageKeysSent = useCallback(
    (direction: "up" | "down", pages: number) => {
      for (let i = 0; i < pages; i++) {
        if (direction === "up") netPagesUp.pageUp();
        else netPagesUp.pageDown();
      }
    },
    [netPagesUp],
  );
  const scrollGestureProps = useMemo<ScrollGestureProps>(
    () => ({
      scrollOverride,
      gestureScrollEnabled,
      connectionEpoch,
      onScrollGesture: reportMisroute,
      onScrollStart: notifyScrollStart,
      onPageKeysSent: handlePageKeysSent,
      onGestureActiveChange: setGestureActive,
      onProgrammaticData: deliverTerminalData,
      isInputBusy: isInputChunking,
      mouseModeOverride: mouseMode,
    }),
    [mouseMode, scrollOverride, gestureScrollEnabled, connectionEpoch, reportMisroute, notifyScrollStart, handlePageKeysSent, deliverTerminalData, isInputChunking],
  );
  const handleScrollOverrideChange = useCallback(
    (value: ScrollOverride) => {
      scrollSettings.setOverride(value);
      if (scrollPanel === "picker") {
        const label = SCROLL_OPTIONS.find((o) => o.value === value)?.announce ?? value;
        setScrollAnnouncement(`Scroll mode: ${label}`);
      }
    },
    [scrollPanel],
  );
  const closeScrollPanel = useCallback(() => setScrollPanel(null), []);
  const openScrollPicker = useCallback(() => {
    markScrollHintSeen();
    setScrollPanel((p) => (p === "picker" ? null : "picker"));
  }, [markScrollHintSeen]);
  const toggleScrollFullPanel = useCallback(() => {
    markScrollHintSeen();
    setScrollPanel((p) => (p === "full" ? null : "full"));
  }, [markScrollHintSeen]);
  const openScrollFullPanel = useCallback(() => setScrollPanel("full"), []);
  // Approximate panel heights in terminal rows (picker: 3 radios + 2 buttons; full: adds switch and notes).
  // Only used to decide inline vs overlay, so a rough constant is enough.
  // terminalRows is re-measured after an inline panel shrinks the terminal, so the choice is latched when the
  // panel opens (reset on close); re-deciding from the shrunken count flip-flops. The latch only upgrades
  // inline -> overlay (e.g. the soft keyboard leaves too few rows); it never downgrades while open.
  const panelOverlayLatchRef = useRef<boolean | null>(null);
  const panelRowsEstimate = scrollPanel === "full" ? SCROLL_FULL_PANEL_ROWS : SCROLL_PICKER_PANEL_ROWS;
  if (scrollPanel === null) panelOverlayLatchRef.current = null;
  else if (panelOverlayLatchRef.current === null) {
    panelOverlayLatchRef.current = shouldRenderPanelAsOverlay(terminalRows - panelRowsEstimate);
  } else if (!panelOverlayLatchRef.current && shouldRenderPanelAsOverlay(terminalRows)) {
    // An inline panel has already taken its rows out of terminalRows, so no estimate is subtracted.
    panelOverlayLatchRef.current = true;
  }
  const panelAsOverlay = panelOverlayLatchRef.current ?? false;
  const panelMaxHeight =
    panelAsOverlay && terminalRows > MIN_ROWS_FOR_OVERLAYS && containerSize.height > 0
      ? Math.round((containerSize.height * (terminalRows - MIN_ROWS_FOR_OVERLAYS)) / terminalRows)
      : undefined;

  const lastEpochRef = useRef(connectionEpoch);
  useEffect(() => {
    if (lastEpochRef.current === connectionEpoch) return;
    lastEpochRef.current = connectionEpoch;
    netPagesUp.invalidate("reconnect");
  }, [connectionEpoch, netPagesUp]);

  // A buffer switch, mouse-mode change or override change reroutes scrolling; skip the initial mount.
  const modeKey = `${scrollMode.bufferType}|${scrollMode.mouseTrackingMode}|${scrollOverride}`;
  const lastModeKeyRef = useRef(modeKey);
  useEffect(() => {
    if (lastModeKeyRef.current === modeKey) return;
    lastModeKeyRef.current = modeKey;
    netPagesUp.invalidate("mode-change");
  }, [modeKey, netPagesUp]);

  // Send a key sequence, applying any active sticky modifier (CTRL or ALT) first.
  // Modifier sequences follow xterm's parameter convention:
  //   modifier 3 = Alt (escape prefix or CSI param ;3)
  //   modifier 5 = Ctrl (CSI param ;5)
  const sendKey = useCallback((keyData: string, programmatic = false) => {
    let data = keyData;

    if (ctrlActive) {
      data = CTRL_KEY_MAP[keyData] ?? keyData;
      setCtrlActive(false);
    } else if (altActive) {
      data = ALT_KEY_MAP[keyData] ?? '\x1b' + keyData;
      setAltActive(false);
    } else if (shiftActive) {
      data = SHIFT_KEY_MAP[keyData] ?? keyData;
      setShiftActive(false);
    }

    (programmatic ? deliverTerminalData : handleTerminalData)(data);
  }, [ctrlActive, altActive, shiftActive, handleTerminalData, deliverTerminalData]);

  // Route-aware PgUp/PgDn (ux.md S4): the same route as the drag, so the keys are an
  // equivalent single-pointer alternative. TUI-route bytes are unchanged from before.
  const sendToolbarPageKey = useCallback((direction: "up" | "down") => {
    mobileDebug.toolbarKey(direction === "up" ? "PageUp" : "PageDown");
    const terminal = xtermRef.current?.terminal ?? null;
    const buffer = terminal?.buffer?.active;
    const canScroll = !!buffer && (direction === "up" ? buffer.viewportY > 0 : buffer.viewportY < buffer.baseY);
    const action = toolbarPageAction({
      route: effectiveScroll.target,
      direction,
      modifiers: { ctrl: ctrlActive, alt: altActive, shift: shiftActive },
      canScroll,
      override: scrollOverride,
    });
    if (action.type === "scroll-pages" && terminal) {
      terminal.scrollPages(action.pages);
      return;
    }
    // A chunked paste is still streaming: page-key bytes would splice into it, so drop the tap (as the drag does).
    if (isInputChunking()) return;
    const bytes = action.type === "send-keys" ? action.bytes : direction === "up" ? PAGE_UP_BYTES : PAGE_DOWN_BYTES;
    const countsTowardNetPages = action.type === "send-keys" && action.countsTowardNetPages;
    if (countsTowardNetPages) {
      if (direction === "up") netPagesUp.pageUp();
      else netPagesUp.pageDown();
    }
    sendKey(bytes, countsTowardNetPages);
  }, [effectiveScroll.target, scrollOverride, ctrlActive, altActive, shiftActive, sendKey, netPagesUp, isInputChunking, xtermRef]);

  // Handle terminal resize with size stability detection
  const sizingRefs = {
    lastResizeRef,
    hasInitiatedConnectionRef,
    hasCachedDimensionsRef,
    sizeStabilityTimeoutRef,
    pendingConnectAfterDisconnectRef,
    isMountedRef,
    metricsRef,
    settleBypassPendingRef,
  };
  const onTerminalResized = useCallback((_cols: number, rows: number) => {
    setTerminalRows(rows);
    setJumpTerminal(xtermRef.current?.terminal ?? null);
    netPagesUp.invalidate("resize");
  }, [netPagesUp, xtermRef]);
  const handleTerminalResize = useTerminalResizeHandler({
    sessionId,
    xtermRef,
    isConnected,
    error,
    connect,
    resize,
    clearBufferBeforeResize,
    setIsWaitingForStableSize,
    onTerminalResized,
    refs: sizingRefs,
  });

  // Monitor connection state changes
  useEffect(() => {
    const wasConnected = previousConnectionStateRef.current;
    previousConnectionStateRef.current = isConnected;

    let postConnectionResizeTimer: ReturnType<typeof setTimeout> | null = null;

    if (!wasConnected && isConnected) {
      latencyProbe.noteConnected();
      selectMarks.connected();
      if (metricsRef.current.connectedTime === null) {
        metricsRef.current.connectedTime = performance.now();
      }
      console.log("[TerminalOutput] Connection established");
      setShowReconnectButton(false);
      setConnectionAttempts(0);
      setDroppedBeforeFirstOutput(false);

      // On reconnect (not first connect), append a separator so the user can see where
      // the reconnection happened. showReconnectBanner being true means we disconnected.
      if (hasEverConnectedRef.current) bumpConnectionEpoch(); // resets gesture/paging state, as the old retry path did
      if (hasEverConnectedRef.current && showReconnectBanner) {
        const terminal = xtermRef.current?.terminal;
        if (terminal && terminal.buffer.active.length > 0) {
          const manager = streamManagerRef.current;
          if (manager) {
            manager.write("\r\n\x1b[2m--- reconnected ---\x1b[0m\r\n");
          }
        }
      }

      // Delay the post-connection resize sync until after layout settles.
      // Firing immediately would start the 200ms throttle clock at T+0, causing
      // the ResizeObserver's settled-layout resize (arriving at T+150ms via its
      // own debounce) to be dropped. Waiting 250ms lets the container stabilise
      // first; by then the ResizeObserver has already sent the correct dims (or
      // nothing changed and we send here as a safety net).
      //
      // force=true (AC4): reconnect must re-sync the server's pane content even
      // when the settled dims exactly match the last value resize()'s RPC-level
      // dedup would otherwise skip the send — a dimension-unchanged reconnect
      // still needs the follow-up currentPaneRequest that only resize() sends.
      postConnectionResizeTimer = setTimeout(() => {
        const settledSize = lastResizeRef.current;
        if (settledSize) {
          console.log(`[TerminalOutput] Post-connection resize sync (delayed, force=true): ${settledSize.cols}x${settledSize.rows}`);
          resize(settledSize.cols, settledSize.rows, true);
        }
      }, 250);
    } else if (wasConnected && !isConnected) {
      console.log("[TerminalOutput] Connection lost, will attempt reconnection");
      // New session: don't drop the spinner before first content arrives.
      if (isInitialScrollbackDoneRef.current) {
        setIsLoadingInitialContent(false);
      } else {
        setDroppedBeforeFirstOutput(true);
      }
    }

    return () => {
      if (postConnectionResizeTimer) {
        clearTimeout(postConnectionResizeTimer);
      }
    };
    // showReconnectBanner is a pre-existing missing dependency: adding it would re-run
    // this effect on every banner toggle. Left alone rather than fixed as a drive-by.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isConnected, resize, xtermRef, latencyProbe, selectMarks]);

  // Story 3.2.1 — reconnecting banner: show after 2s of disconnection (if was ever connected)
  useEffect(() => {
    if (isConnected) {
      hasEverConnectedRef.current = true;
      if (bannerTimerRef.current) {
        clearTimeout(bannerTimerRef.current);
        bannerTimerRef.current = null;
      }
      setShowReconnectBanner(false);
      return;
    }

    if (!hasEverConnectedRef.current) return; // never connected — don't show banner

    bannerTimerRef.current = setTimeout(() => {
      if (!isConnected) {
        setShowReconnectBanner(true);
      }
    }, 2000);

    return () => {
      if (bannerTimerRef.current) {
        clearTimeout(bannerTimerRef.current);
        bannerTimerRef.current = null;
      }
    };
  }, [isConnected]);

  // A pane that stays disconnected for 5s gets a manual Reconnect (the hook keeps retrying with
  // backoff, which can be 10-30s between tries, so the user needs a way to retry now).
  useEffect(() => {
    if (isConnected) {
      setShowReconnectButton(false);
      return;
    }
    if (!hasEverConnectedRef.current) return;
    const timer = setTimeout(() => setShowReconnectButton(true), 5000);
    return () => clearTimeout(timer);
  }, [isConnected]);

  // Clear loading overlay when max reconnect attempts reached
  useEffect(() => {
    if (connectionAttempts >= 5) {
      setIsLoadingInitialContent(false);
    }
  }, [connectionAttempts]);

  // Scroll to bottom whenever loading finishes (session open or switch)
  useEffect(() => {
    if (!isLoadingInitialContent && xtermRef.current?.terminal) {
      const terminal = xtermRef.current.terminal;
      requestAnimationFrame(() => {
        terminal.scrollToBottom();
        setTimeout(() => terminal.scrollToBottom(), 100);
      });
    }
  }, [isLoadingInitialContent, xtermRef]);

  // Task 1.4.5b — every requestScrollback call site (the tmux-native trigger
  // below and Story 1.4.0's alt-screen wheel/touch triggers) funnels through
  // this one wrapper so the loading pill can't drift out of sync with which
  // trigger actually fired.
  const requestScrollbackWithPill = useCallback((fromSequence: number, limit: number) => {
    startScrollLoadingTimers(altScreenActiveRef.current ? lastKnownAppProgramRef.current : undefined);
    requestScrollback(fromSequence, limit);
  }, [requestScrollback, startScrollLoadingTimers]);

  // Story 1.4.0 (Task 1.4.0c) — shared guard-and-call body for the alt-screen
  // wheel (Task 1.4.0b) and touch (via useTerminalGestures) triggers, so the
  // two paths can't drift apart. For an alt-screen session the "more
  // available" guard is hasMoreAppScrollbackRef (Task 1.4.4b) — this feature's
  // own flag — never the pager's hasMore, which a pure alt-screen session's
  // tmux-native path never touches and so would never flip false.
  const triggerAltScreenScrollUp = useCallback(() => {
    if (!hasMoreAppScrollbackRef.current || !isConnected) return;
    const page = scrollbackPager.tryBeginIgnoringHasMore();
    if (page) requestScrollbackWithPill(page.fromSequence, page.limit);
  }, [isConnected, requestScrollbackWithPill, scrollbackPager]);

  // Stable accessor for useTerminalGestures's isAltScreenActive option
  // (Task 1.4.0c) — reads the same ref the wheel listener above holds.
  const isAltScreenActive = useCallback(() => altScreenActiveRef.current, []);
  // useTerminalGestures calls this with a line count (Task 1.4.0c); the
  // trigger itself doesn't scale by drag magnitude, matching the wheel
  // trigger's deltaY-direction-only behavior.
  const onAltScreenScrollUp = useCallback(() => {
    if (scrollSettings.getOverride() !== "local") triggerAltScreenScrollUp();
  }, [triggerAltScreenScrollUp]);

  // Story 3 (Task 3.4) — part 2 of usePooledTerminal (see that hook's call
  // site near the top of this component and its own doc comment for why
  // this is a separate call, made here once all four callbacks it needs
  // exist).
  // The mobile input layer's chrome and host. Both are inert (null / undefined) off the Android class.
  const modifiersRef = useRef({ ctrl: ctrlActive, alt: altActive, shift: shiftActive });
  modifiersRef.current = { ctrl: ctrlActive, alt: altActive, shift: shiftActive };
  const mobileChrome = useMobileInputChrome({
    streamState: isConnected ? "connected" : "disconnected",
    readOnly,
    toolbarPx: isKeyboardVisible && !readOnly ? MOBILE_TOOLBAR_PX : 0,
    getCellHeightPx: () => {
      const term = xtermRef.current?.terminal;
      return term ? getCellDimensions(term).cellH : 0;
    },
    source: {
      onData: (bytes) => handleTerminalData(bytes),
      getModifiers: () => modifiersRef.current,
      consumeModifiers: () => {
        modifiersRef.current = { ctrl: false, alt: false, shift: false };
        setCtrlActive(false);
        setAltActive(false);
        setShiftActive(false);
      },
    },
  });

  usePooledTerminalCallbacks(effectiveSessionId, isVisible !== false, {
    mobileInput: mobileChrome.host ? { host: mobileChrome.host, isConnected } : undefined,
    onData: handleTerminalData,
    onResize: handleTerminalResize,
    isAltScreenActive,
    onAltScreenScrollUp,
    scrollGesture: scrollGestureProps,
    onScrollModeChange: handleScrollModeChange,
    windowActive,
  });

  // Read-only view: xterm itself stops emitting keystrokes. handleTerminalData and the flow-control
  // hook drop anything that still gets through, and the server drops it again (Story 5.1).
  // The pooled xterm mounts lazily, so this re-checks on every render (a cheap property compare).
  useEffect(() => {
    const options = xtermRef.current?.terminal?.options;
    if (options && options.disableStdin !== readOnly) options.disableStdin = readOnly;
  });

  // Task 2.3.1 — DOM scroll listener to detect near-top-of-buffer and trigger paged history load.
  // Uses DOM 'scroll' event on terminal.element (NOT terminal.onScroll, which only fires on buffer
  // writes, not user scroll gestures — see xterm.js issues #3201, #3864).
  // Task 1.4.0b — a `wheel` listener lives in this same effect: alt-screen
  // sessions (the case this whole feature exists for) never move viewportY,
  // so the 'scroll' listener above never fires for them (research/architecture.md §3).
  useEffect(() => {
    if (isLoadingInitialContent) return; // Don't attach until initial content is loaded

    const terminal = xtermRef.current?.terminal;
    if (!terminal?.element) return;

    // xterm.js scrolls the .xterm-viewport child element, not the root terminal.element —
    // attaching the listener to terminal.element would never fire on scroll (Bug 5 fix).
    const scrollEl = terminal.element?.querySelector('.xterm-viewport') ?? terminal.element;

    const onScroll = () => {
      const viewportY = terminal.buffer.active.viewportY;
      if (!scrollbackPager.isNearTop(viewportY) || !isConnected) return;
      const page = scrollbackPager.tryBegin();
      if (!page) return;
      console.log(`[TerminalOutput] Near top of buffer (viewportY=${viewportY}), requesting older scrollback from seq ${page.fromSequence}`);
      requestScrollbackWithPill(page.fromSequence, page.limit);
    };

    // Task 1.4.0b — when altScreenActive, viewportY-gated 'scroll' never fires
    // (or is meaningless), so a wheel scroll-up gesture is the trigger instead.
    // No conflict with existing handlers: nothing else registers a 'wheel'
    // listener on this element (confirmed by grep across XtermTerminal.tsx).
    const onWheel = (e: Event) => {
      const deltaY = (e as WheelEvent).deltaY;
      if (altScreenActiveRef.current && deltaY < 0 && scrollSettings.getOverride() !== "local") {
        triggerAltScreenScrollUp();
      }
    };

    scrollEl?.addEventListener('scroll', onScroll, { passive: true });
    scrollEl?.addEventListener('wheel', onWheel, { passive: true });
    // ghostty-web draws to a canvas: there is no .xterm-viewport DOM scroller, so the DOM 'scroll'
    // listener never fires and older history would never be requested. Its onScroll fires on every
    // user-driven viewport move (wheel, PgUp, touch drag, scrollbar).
    const ghosttyScroll = terminal.element?.querySelector('.xterm-viewport')
      ? undefined
      : terminal.onScroll?.(onScroll);
    return () => {
      scrollEl?.removeEventListener('scroll', onScroll);
      scrollEl?.removeEventListener('wheel', onWheel);
      ghosttyScroll?.dispose();
    };
  }, [isLoadingInitialContent, isConnected, requestScrollbackWithPill, triggerAltScreenScrollUp, scrollbackPager, xtermRef]);

  // Starts the connection for a session: pre-size from cache, then session-switch
  // connect, then post-disconnect connect. The effects inside run in that fixed
  // order -- see the ORDERING INVARIANT in useSessionConnectionBootstrap.
  useSessionConnectionBootstrap({
    sessionId,
    containerWidth: containerSize.width,
    containerHeight: containerSize.height,
    terminalContainerRef,
    xtermRef,
    isConnected,
    connect,
    setIsWaitingForStableSize,
    setIsLoadingInitialContent,
    setConnectionAttempts,
    setShowReconnectButton,
    previousConnectionStateRef,
    streamManagerRef,
    refs: sizingRefs,
  });

  // When terminal becomes visible (e.g. session switch in pool), refit through the sampler + focus.
  // Story 3 (Task 3.5) — usePooledTerminal's docking effect also fits+focuses on dock; this is a
  // harmless second attempt (both idempotent).
  useEffect(() => {
    if (isVisible && xtermRef.current) {
      xtermRef.current.refit({ reason: 'visibility' });
      xtermRef.current.focus();
    }
  }, [isVisible, xtermRef]);

  // On-screen keyboard / URL bar: refit once visualViewport height and offsetTop stop changing.
  // Sole viewport-driven fit path; the sampler in XtermTerminal owns the actual fit
  // (ADR-002: a direct fit() off visualViewport raced that sampler, so we only call refit()).
  useEffect(() => {
    return createViewportSettle(window.visualViewport, createRafScheduler(), {
      stableFrames: DEFAULT_STABLE_FRAMES,
      maxWaitMs: DEFAULT_MAX_WAIT_MS,
      onSettled: (snapshot) => {
        mobileDebug.log("vp-settle", snapshot);
        netPagesUp.invalidate("resize");
        const xterm = xtermRef.current;
        if (!xterm) return; // no refit issued, so no bypass to arm
        settleBypassPendingRef.current = true;
        xterm.refit({
          reason: 'viewport-settle',
          // The fit ended without a size change (or exhausted retries): drop the unused bypass.
          onFitted: () => { settleBypassPendingRef.current = false; },
        });
      },
    });
  }, [netPagesUp, xtermRef]);

  const handleManualReconnect = useCallback(() => {
    console.log("[TerminalOutput] Manual reconnect requested");
    setConnectionAttempts(0);
    setShowReconnectButton(false);
    bumpConnectionEpoch();
    connect();
  }, [connect, bumpConnectionEpoch]);

  const handleToggleDebug = useCallback(() => {
    const newDebugMode = !debugMode;
    setDebugMode(newDebugMode);

    if (typeof window !== "undefined") {
      if (newDebugMode) {
        localStorage.setItem("debug-terminal", "true");
        console.log("%c[TerminalOutput] Debug mode ENABLED", "color: #00ff00; font-weight: bold");
        console.log("All terminal refresh and write operations will be logged");
      } else {
        localStorage.removeItem("debug-terminal");
        console.log("%c[TerminalOutput] Debug mode DISABLED", "color: #ff0000; font-weight: bold");
      }
    }
  }, [debugMode]);

  const handleToggleLogStream = useCallback(() => {
    const next = !logStreamEnabled;
    setLogStreamEnabled(next);
    if (typeof window !== "undefined") {
      if (next) {
        localStorage.setItem("stapler-squad-remote-debug", "true");
      } else {
        localStorage.removeItem("stapler-squad-remote-debug");
      }
    }
  }, [logStreamEnabled]);

  const handleCopyOutput = () => {
    const selectedText = xtermRef.current?.terminal?.getSelection();
    if (selectedText) {
      navigator.clipboard.writeText(selectedText).catch(() => {
        document.execCommand('copy');
      });
    }
  };

  const showPasteError = useCallback((msg: string) => {
    if (pasteErrorTimerRef.current) clearTimeout(pasteErrorTimerRef.current);
    setPasteError(msg);
    pasteErrorTimerRef.current = setTimeout(() => setPasteError(null), 2500);
  }, []);

  // Upload a pasted image and inject the returned server-side path.
  const uploadPastedImage = useCallback(async (blob: Blob, contentType: string) => {
    try {
      // Strip the "data:image/...;base64," prefix
      const base64 = await new Promise<string>((resolve, reject) => {
        const reader = new FileReader();
        reader.onload = () => resolve((reader.result as string).split(',')[1]);
        reader.onerror = reject;
        reader.readAsDataURL(blob);
      });
      const resp = await fetch(`${baseUrl}/upload/file`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ data: base64, contentType }),
      });
      if (!isMountedRef.current) return;
      if (resp.ok) {
        const { path } = await resp.json();
        if (isMountedRef.current) handleTerminalData(path);
      } else {
        const msg = await resp.text().catch(() => `HTTP ${resp.status}`);
        console.warn('[TerminalOutput] Image upload failed:', msg);
        if (isMountedRef.current) showPasteError('Upload failed');
      }
    } catch (err) {
      console.warn('[TerminalOutput] Image upload failed:', err);
      if (isMountedRef.current) showPasteError('Upload failed');
    }
  }, [baseUrl, handleTerminalData, showPasteError]);

  // Read from clipboard and inject into the terminal.
  // Text is sent directly; images are uploaded to the server and the resulting
  // file path is inserted so the terminal process (e.g. Claude Code) can read
  // the image from disk via normal file path conventions.
  const handlePaste = useCallback(async () => {
    try {
      // navigator.clipboard.read() supports both text and image items
      if (navigator.clipboard?.read) {
        const items = await navigator.clipboard.read();
        for (const item of items) {
          const imageType = item.types.find(t => t.startsWith('image/'));
          if (imageType) {
            await uploadPastedImage(await item.getType(imageType), imageType);
            return;
          }
          if (item.types.includes('text/plain')) {
            const blob = await item.getType('text/plain');
            const text = await blob.text();
            if (text) handleTerminalData(text);
            return;
          }
        }
      } else {
        // Fallback: text-only clipboard API
        const text = await navigator.clipboard.readText();
        if (text) handleTerminalData(text);
      }
    } catch (err) {
      console.warn('[TerminalOutput] Clipboard access failed:', err);
      if (pasteErrorTimerRef.current) clearTimeout(pasteErrorTimerRef.current);
      setPasteError('Clipboard access denied');
      pasteErrorTimerRef.current = setTimeout(() => setPasteError(null), 2500);
    }
  }, [handleTerminalData, uploadPastedImage]);

  // Keyboard paste (Cmd+V, Ctrl+Shift+V, soft-keyboard paste) fires a DOM paste
  // event that carries the clipboard synchronously. xterm and the mobile input
  // textarea drop image-only pastes, so intercept them here, before they reach
  // xterm. Text pastes fall through untouched.
  const handleKeyboardPaste = useCallback((e: React.ClipboardEvent) => {
    if (readOnly) return;
    const items = e.clipboardData?.items;
    if (!items) return;
    const imageItem = Array.from(items).find(
      (it) => it.kind === 'file' && it.type.startsWith('image/'),
    );
    const blob = imageItem?.getAsFile();
    if (!imageItem || !blob) return;
    e.preventDefault();
    e.stopPropagation();
    void uploadPastedImage(blob, imageItem.type);
  }, [readOnly, uploadPastedImage]);

  const handleScrollToBottom = () => {
    if (xtermRef.current?.terminal) {
      xtermRef.current.terminal.scrollToBottom();
    }
  };

  // Upload a batch of files sequentially, inserting each path into the terminal.
  // Shared by the file-picker inputs and drag-and-drop.
  const uploadFileList = useCallback(async (fileArray: File[]) => {
    const total = fileArray.length;
    setUploadingCount(total);
    setUploadError(null);
    setUploadSuccess(null);

    let successCount = 0;
    let lastUploadedPath = "";
    for (let i = 0; i < total; i++) {
      const file = fileArray[i];
      // Update count as we progress through the batch.
      setUploadingCount(total - i);
      try {
        const formData = new FormData();
        formData.append("session_id", sessionId);
        formData.append("file", file);

        // Do NOT set Content-Type header — browser sets it with multipart boundary.
        const resp = await fetch(`${baseUrl}/v1/upload-image`, {
          method: "POST",
          body: formData,
        });

        if (resp.ok) {
          const data = await resp.json() as { path: string; filename: string };
          // Always attempt to insert — sendInput silently no-ops when disconnected.
          handleTerminalData(data.path + " ");
          successCount++;
          lastUploadedPath = data.path;
        } else {
          let msg = "Upload failed";
          if (resp.status === 413) msg = "File too large (max 10 MB)";
          else if (resp.status === 404) msg = "Session not found";
          setUploadError(msg);
          if (uploadErrorTimerRef.current) clearTimeout(uploadErrorTimerRef.current);
          uploadErrorTimerRef.current = setTimeout(() => setUploadError(null), 3000);
          break;
        }
      } catch {
        setUploadError("Network error");
        if (uploadErrorTimerRef.current) clearTimeout(uploadErrorTimerRef.current);
        uploadErrorTimerRef.current = setTimeout(() => setUploadError(null), 3000);
        break;
      }
    }

    setUploadingCount(0);
    if (successCount > 0) {
      // If terminal is disconnected, the path silently dropped — copy it to clipboard
      // and show the filename so the user can see what was uploaded.
      if (!isConnected && lastUploadedPath) {
        navigator.clipboard?.writeText(lastUploadedPath).catch(() => {});
      }
      const label = successCount === 1 && lastUploadedPath
        ? lastUploadedPath.split("/").pop() ?? "file"
        : `${successCount} files`;
      const msg = isConnected ? `✓ ${label} inserted` : `✓ ${label} saved — path copied`;
      setUploadSuccess(msg);
      if (uploadSuccessTimerRef.current) clearTimeout(uploadSuccessTimerRef.current);
      uploadSuccessTimerRef.current = setTimeout(() => setUploadSuccess(null), 4000);
    }
  }, [sessionId, baseUrl, handleTerminalData, isConnected]);

  const handleFilesUpload = useCallback((e: React.ChangeEvent<HTMLInputElement>) => {
    const fileList = e.target.files;
    if (!fileList || fileList.length === 0) return;

    // Extract File objects before resetting the input — iOS Safari invalidates FileList
    // items after e.target.value = "" because it uses lazy references.
    const fileArray = Array.from(fileList);

    // Reset input so the same file(s) can trigger onChange again.
    e.target.value = "";

    void uploadFileList(fileArray);
  }, [uploadFileList]);

  // Drag-and-drop of OS files onto the terminal. Desktop-only and not for read-only sessions.
  const canAcceptDrop = !readOnly && hasFinePointer;
  const { isDragOver, dropHandlers } = useFileDrop(canAcceptDrop, uploadFileList);

  // Synchronous click handlers — MUST NOT have await before .click() (iOS Safari requirement).
  const handleCameraButtonClick = useCallback(() => {
    cameraInputRef.current?.click();
  }, []);

  const handleGalleryButtonClick = useCallback(() => {
    galleryInputRef.current?.click();
  }, []);

  const handleFilesButtonClick = useCallback(() => {
    filesInputRef.current?.click();
  }, []);

  const handleClear = () => {
    if (xtermRef.current && xtermRef.current.terminal) {
      const terminal = xtermRef.current.terminal;
      const startTime = performance.now();
      refreshCountRef.current++;

      console.log('[TerminalOutput] Clear requested', {
        refreshCount: refreshCountRef.current,
        bufferSize: terminal.buffer.active.length,
        rows: terminal.rows,
        cols: terminal.cols,
        scrollbackSize: terminal.buffer.normal.length
      });

      xtermRef.current.clear();
      const clearTime = performance.now();

      terminal.refresh(0, terminal.rows - 1);
      const refreshTime = performance.now();

      terminal.write('\x1b[H');
      const cursorResetTime = performance.now();

      console.log('[TerminalOutput] Clear completed with forced refresh', {
        refreshCount: refreshCountRef.current,
        clearDuration: `${(clearTime - startTime).toFixed(2)}ms`,
        refreshDuration: `${(refreshTime - clearTime).toFixed(2)}ms`,
        cursorResetDuration: `${(cursorResetTime - refreshTime).toFixed(2)}ms`,
        totalDuration: `${(cursorResetTime - startTime).toFixed(2)}ms`,
        refreshedRows: `0-${terminal.rows - 1}`,
        viewport: {
          rows: terminal.rows,
          cols: terminal.cols,
          scrollTop: terminal.buffer.active.viewportY
        }
      });
    }
  };

  // The fit completes asynchronously (sampler, rAF), so the forced resize message is sent from
  // onFitted with the post-fit dims. The latest connection state is read when it fires, not when
  // the button was tapped.
  const manualResizeLatestRef = useRef({ isConnected, resize, clearBufferBeforeResize });
  useEffect(() => {
    manualResizeLatestRef.current = { isConnected, resize, clearBufferBeforeResize };
  });

  const handleManualResize = () => {
    console.log("[TerminalOutput] Manual resize triggered");
    xtermRef.current?.refit({
      reason: 'manual-resize',
      onFitted: ({ cols, rows, stale }) => {
        const latest = manualResizeLatestRef.current;
        // Forcing a resize (which also clears the local buffer) with pre-hide dims would redraw at a size the container no longer has.
        if (stale) {
          console.log(`[TerminalOutput] Manual resize skipped: container never became visible (stale ${cols}x${rows})`);
          return;
        }
        console.log(`[TerminalOutput] Terminal resized to ${cols}x${rows}`);
        if (!isMountedRef.current || !latest.isConnected) return;
        console.log(`[TerminalOutput] Forcing resize message to backend: ${cols}x${rows}`);
        lastResizeRef.current = { cols, rows };
        latest.clearBufferBeforeResize();
        latest.resize(cols, rows, true);
      },
    });
  };

  // Epic 4.2, Story 4.2.2 (Task 4.2.2b) — best-effort resize-mismatch signal
  // for ConnectionCountIndicator's tooltip. No wire field carries "did this
  // tab's ResizeVote win the hub's negotiation" (out of this UI-only epic's
  // scope), so this compares what this tab last asked to resize to
  // (lastResizeRef, set in handleTerminalResize) against xterm's actual
  // applied dimensions — if they differ, another connection's vote is
  // constraining this tab's pane size. Never shown speculatively: both refs
  // must have resolved values before a mismatch is reported (UX-AC-10).
  const appliedTerminal = xtermRef.current?.terminal;
  const hasResizeSizeMismatch = !!(
    lastResizeRef.current &&
    appliedTerminal &&
    (appliedTerminal.cols !== lastResizeRef.current.cols || appliedTerminal.rows !== lastResizeRef.current.rows)
  );

  const allSecondaryActions = [
    {
      key: 'copy',
      icon: '📋',
      label: 'Copy',
      ariaLabel: 'Copy terminal output to clipboard',
      title: 'Copy selected terminal text to clipboard',
      extraClass: '',
      handler: () => {
        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "copy" } });
        handleCopyOutput();
      },
    },
    {
      key: 'paste',
      icon: '📎',
      label: 'Paste',
      ariaLabel: 'Paste from clipboard',
      title: 'Paste from clipboard',
      extraClass: undefined,
      handler: () => {
        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "paste" } });
        void handlePaste();
      },
    },
    {
      key: 'bottom',
      icon: '↓',
      label: 'Bottom',
      ariaLabel: 'Scroll to bottom',
      title: 'Scroll to bottom',
      extraClass: '',
      handler: () => {
        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "bottom" } });
        handleScrollToBottom();
      },
    },
    {
      key: 'clear',
      icon: '🗑️',
      label: 'Clear',
      ariaLabel: 'Clear terminal',
      title: 'Clear terminal',
      extraClass: '',
      handler: () => {
        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "clear" } });
        handleClear();
      },
    },
    {
      key: 'scrolling',
      icon: '↕️',
      label: 'Scrolling',
      ariaLabel: 'Scrolling settings',
      title: 'How dragging scrolls, and touch gestures',
      extraClass: '',
      handler: toggleScrollFullPanel,
    },
    {
      key: 'mouse',
      icon: '🖱️',
      label: mouseMode === 'none' ? 'Mouse' : 'Mouse ON',
      ariaLabel: mouseMode === 'none' ? 'Enable mouse mode for terminal apps (vim, tmux)' : 'Disable mouse mode — enables text selection',
      title: mouseMode === 'none' ? 'Mouse OFF — tap to enable for vim/tmux' : 'Mouse ON — tap to disable, enables selection',
      extraClass: mouseMode === 'any' ? styles.mouseModeActive : '',
      handler: () => {
        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "mouse", state: mouseMode === 'none' ? 'on' : 'off' } });
        toggleMouseMode();
      },
    },
  ];
  const secondaryActions = readOnly ? allSecondaryActions.filter((a) => a.key !== 'paste') : allSecondaryActions;

  const isConnectingState = terminalState === "CONNECTING" || terminalState === "LOADING";

  // Rendered in both the desktop toolbar and the mobile overflow row; the hidden file <input>s stay in toolbarActions. The overflow row stays open on click so upload status on the Gallery label remains visible.
  const renderUploadButtons = () => readOnly ? null : (
    <>
      <button
        className={styles.toolbarButton}
        onClick={() => {
          track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "gallery" } });
          handleGalleryButtonClick();
        }}
        disabled={uploadingCount > 0}
        title="Attach image(s) from gallery — multi-select supported"
        aria-label={uploadingCount > 0 ? `Uploading ${uploadingCount} file(s)...` : "Attach images from gallery"}
      >
        {uploadSuccess ? `✅ ${uploadSuccess}` : uploadError ? `⚠️ ${uploadError}` : uploadingCount > 0 ? `⏳ ${uploadingCount}…` : "🖼️ Gallery"}
      </button>
      <button
        className={styles.toolbarButton}
        onClick={() => {
          track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "files" } });
          handleFilesButtonClick();
        }}
        disabled={uploadingCount > 0}
        title="Attach any file(s) — multi-select, all types accepted"
        aria-label={uploadingCount > 0 ? `Uploading ${uploadingCount} file(s)...` : "Attach files"}
      >
        {uploadingCount > 0 ? `⏳ ${uploadingCount}…` : "📁 Files"}
      </button>
      {/* Camera — hidden on fine-pointer devices, visible on touch */}
      <button
        className={`${styles.toolbarButton} ${styles.mobileOnlyUpload}`}
        onClick={() => {
          track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "camera" } });
          handleCameraButtonClick();
        }}
        disabled={uploadingCount > 0}
        title="Take a photo — opens camera directly"
        aria-label={uploadingCount > 0 ? `Uploading ${uploadingCount} file(s)...` : "Take photo with camera"}
      >
        {uploadingCount > 0 ? `⏳ ${uploadingCount}…` : "📷"}
      </button>
    </>
  );

  return (
    <div className={styles.container} data-touch-root="">
      <div className={styles.toolbar} ref={toolbarRef}>
        <div className={styles.status}>
          {isExternal && (
            <span className={styles.externalLabel} title="External session via ssq-mux">
              🔗 External
            </span>
          )}
          <span
            className={`${styles.statusIndicator} ${
              isConnected
                ? styles.connected
                : isWaitingForStableSize || isConnectingState
                  ? styles.stabilizing
                  : styles.disconnected
            }`}
          />
          <span className={styles.statusText} data-testid="terminal-connection-status">
            {isConnected
              ? "Connected"
              : isWaitingForStableSize
                ? "Initializing..."
                : isConnectingState
                  ? "Connecting..."
                  : "Disconnected"}
          </span>
          {!isConnected && connectionAttempts > 0 && connectionAttempts < 5 && (
            <span className={styles.statusText}>
              {" "}• Reconnecting (attempt {connectionAttempts}/5)...
            </span>
          )}
          {!isConnected && connectionAttempts >= 5 && !isServerUnreachable && (
            <span className={styles.errorText}> • Terminal unavailable</span>
          )}
          {isHardFailed && (
            <span className={styles.errorText}> • Terminal unavailable</span>
          )}
          {isServerUnreachable && !isConnected && !isHardFailed && (
            <span className={styles.statusText}> • Server unreachable, retrying</span>
          )}
          {/* Epic 4.2, Story 4.2.2 — renders only when connectionCount > 1 */}
          <ConnectionCountIndicator count={connectionCount} sizeMismatch={hasResizeSizeMismatch} pulse={connectionPulse} />
        </div>
        <div className={styles.actions}>
          {/* Toolbar toggle — always visible on mobile; hidden on desktop via CSS */}
          <button
            className={styles.toolbarToggle}
            onClick={toggleToolbar}
            aria-label="Toggle toolbar"
            aria-expanded={toolbarExpanded}
            data-testid="toolbar-toggle"
          >
            {toolbarExpanded ? '✕' : '⋯'}
          </button>
          {/* Keyboard toggle — always visible so users can find it without expanding toolbar; absent in a read-only view */}
          {!readOnly && (
            <button
              className={`${styles.toolbarButton} ${styles.mobileKeyboardToggle}`}
              onClick={toggleMobileKeyboard}
              aria-label={isKeyboardVisible ? "Hide mobile keyboard" : "Show mobile keyboard"}
              aria-expanded={isKeyboardVisible}
              title={isKeyboardVisible ? "Hide mobile keyboard" : "Show mobile keyboard"}
            >
              ⌨️
            </button>
          )}
          {/* Reconnect always visible when needed, regardless of toolbar state */}
          {(showReconnectButton || isHardFailed || (isServerUnreachable && !isConnected)) && (
            <button
              className={styles.toolbarButton}
              onClick={handleManualReconnect}
              title="Reconnect to terminal"
              aria-label="Reconnect to terminal"
            >
              🔄 Reconnect
            </button>
          )}
          {/* Redraw (formerly "Resize") — always visible so a blank screen is recoverable with the toolbar collapsed */}
          <button
            className={styles.toolbarButton}
            onClick={() => {
              track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "resize" } });
              handleManualResize();
            }}
            aria-label="Redraw terminal (fixes a blank screen)"
            title="Redraw terminal (fixes a blank screen)"
          >
            ↔️<span className={styles.toolbarButtonLabel}> Redraw</span>
          </button>
          {/* Scroll mode chip — outside the toolbarExpanded conditional so it is reachable with the toolbar collapsed */}
          <ScrollModeChip
            effectiveTarget={effectiveScroll.target}
            gestureScrollEnabled={gestureScrollEnabled}
            onClick={openScrollPicker}
            visibleRows={terminalRows}
            highlighted={misrouteCue.highlighted}
            announcement={misrouteCue.announcement}
            suppressAnnouncements={scrollPanel !== null}
            getTouchSurface={getTouchSurface}
            buttonRef={scrollChipRef}
          />
          <div role="status" aria-live="polite" className={srOnly} data-testid="scroll-mode-announcer">
            {scrollAnnouncement}
          </div>
          {toolbarExpanded && (
            <div className={styles.toolbarActions} data-testid="toolbar-actions">
              {/* Secondary actions (Copy, Paste, Bottom, Clear, Mouse) — inline on desktop, hidden on mobile */}
              <div className={styles.secondaryGroup} data-testid="toolbar-secondary">
                {secondaryActions.map((action) => (
                  // action.handler (defined in secondaryActions above) always calls track() itself
                  // analytics-exempt
                  <button
                    key={action.key}
                    className={`${styles.toolbarButton}${action.extraClass ? ` ${action.extraClass}` : ''}`}
                    onClick={action.handler}
                    aria-label={action.ariaLabel}
                    title={action.title}
                  >
                    {action.icon} {action.label}
                  </button>
                ))}
              </div>
              {/* Hidden inputs for the three upload modes */}
              {/* Camera — capture="environment" triggers native camera on Android/iOS */}
              <input
                ref={cameraInputRef}
                type="file"
                accept="image/*"
                capture="environment"
                style={{ display: "none" }}
                onChange={handleFilesUpload}
                aria-hidden="true"
              />
              {/* Gallery — multi-select photo picker */}
              <input
                ref={galleryInputRef}
                type="file"
                accept="image/*"
                multiple
                style={{ display: "none" }}
                onChange={handleFilesUpload}
                aria-hidden="true"
              />
              {/* Files — any file type, multi-select */}
              <input
                ref={filesInputRef}
                type="file"
                accept="*/*"
                multiple
                style={{ display: "none" }}
                onChange={handleFilesUpload}
                aria-hidden="true"
              />
              {/* Inline on desktop; on mobile the same buttons render in the overflow row */}
              <span className={styles.desktopOnlyUploads}>{renderUploadButtons()}</span>
              {/* Output filter toggle — opt-in, display-only */}
              <button
                className={styles.toolbarButton}
                onClick={() => {
                  track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "output-filter", state: filterOpen ? "closed" : "open" } });
                  setFilterOpen((open) => !open);
                }}
                aria-label={filterOpen ? "Close output filter" : "Filter terminal output"}
                aria-pressed={filterOpen}
                data-testid="toolbar-filter-toggle"
                title="Filter terminal output (display only)"
              >
                🔎
              </button>
              {/* Dev tools toggle */}
              <button
                ref={devToggleRef}
                className={`${styles.toolbarButton} ${styles.devOnly}`}
                onClick={handleDevGroupToggle}
                aria-label={devGroupOpen ? "Collapse developer tools" : "Expand developer tools"}
                aria-expanded={devGroupOpen}
                aria-controls="toolbar-dev-group-inner"
                data-testid="toolbar-dev-toggle"
                title="Developer tools: Debug, Log Stream, Record, Raw"
              >
                ⚙{devGroupOpen ? ' ▴' : ' ▾'}
              </button>
              {/* Dev panel — inline expansion */}
              {devGroupOpen && (
                <div
                  className={styles.devGroupPanel}
                  data-testid="toolbar-dev-group"
                >
                  <div
                    id="toolbar-dev-group-inner"
                    role="group"
                    aria-label="Developer tools"
                    className={styles.devGroup}
                  >
                    <button
                      className={`${styles.toolbarButton} ${styles.devOnly} ${debugMode ? styles.debugActive : ''}`}
                      onClick={() => {
                        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "debug", state: debugMode ? "off" : "on" } });
                        handleToggleDebug();
                      }}
                      title={debugMode ? "Disable debug logging" : "Enable debug logging"}
                      aria-label={debugMode ? "Disable debug mode" : "Enable debug mode"}
                      style={debugMode ? { backgroundColor: '#2a4', color: 'white', fontWeight: 'bold' } : {}}
                    >
                      🛠️ {debugMode ? 'Debug ON' : 'Debug'}
                    </button>
                    <button
                      className={`${styles.toolbarButton} ${styles.devOnly} ${logStreamEnabled ? styles.debugActive : ''}`}
                      onClick={() => {
                        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "log-stream", state: logStreamEnabled ? "off" : "on" } });
                        handleToggleLogStream();
                      }}
                      title={logStreamEnabled ? "Stop forwarding verbose per-frame debug traces to server (info/warn/error always stream)" : "Also forward verbose per-frame debug traces to server (info/warn/error always stream automatically)"}
                      aria-label={logStreamEnabled ? "Disable verbose debug trace streaming" : "Enable verbose debug trace streaming"}
                      style={logStreamEnabled ? { backgroundColor: '#2a4', color: 'white', fontWeight: 'bold' } : {}}
                    >
                      📡 {logStreamEnabled ? 'Debug Traces ON' : 'Debug Traces'}
                    </button>
                    <button
                      className={`${styles.toolbarButton} ${styles.devOnly}`}
                      onClick={() => {
                        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "record", state: isRecording ? "off" : "on" } });
                        if (isRecording) {
                          stopRecording();
                          setIsRecording(false);
                        } else {
                          startRecording();
                          setIsRecording(true);
                        }
                      }}
                      title={isRecording ? "Stop recording" : "Start recording terminal output"}
                      aria-label={isRecording ? "Stop recording terminal output" : "Start recording terminal output"}
                      style={isRecording ? { backgroundColor: '#ff4444', color: 'white' } : {}}
                    >
                      {isRecording ? '⏹️ Stop Rec' : '⏺️ Record'}
                    </button>
                    {/* Handedness shortcut — toggles left/right-handed mobile layout */}
                    <button
                      className={`${styles.toolbarButton} ${styles.devOnly}`}
                      onClick={() => {
                        track({ name: "toolbar_button_click", category: "user_action", sessionId, component: "TerminalOutput", labels: { button: "handedness", state: leftHanded ? "right" : "left" } });
                        toggleHandedness();
                      }}
                      aria-label={leftHanded ? "Switch to right-handed layout" : "Switch to left-handed layout"}
                      aria-pressed={leftHanded}
                      title="Toggle left/right-handed mobile layout"
                    >
                      {leftHanded ? "✋ Left" : "🤚 Right"}
                    </button>
                  </div>
                </div>
              )}
              {/* More ▾ trigger — only visible on mobile, opens overflow row below toolbar */}
              <button
                className={`${styles.toolbarButton} ${styles.mobileMoreButton} ${mobileOverflowOpen ? styles.mobileMoreActive : ''}`}
                onClick={() => setMobileOverflowOpen(o => !o)}
                aria-label={mobileOverflowOpen ? 'Close more tools' : 'More tools'}
                aria-expanded={mobileOverflowOpen}
                data-testid="toolbar-more-button"
              >
                {mobileOverflowOpen ? '✕ Less' : 'More ▾'}
              </button>
            </div>
          )}
        </div>
      </div>
      {/* Mobile overflow row — appears below toolbar when More is open; hidden on desktop */}
      {mobileOverflowOpen && toolbarExpanded && (
        <div className={styles.mobileOverflowRow} data-testid="toolbar-overflow-row" ref={overflowRowRef}>
          {secondaryActions.map((action) => (
            // action.handler (defined in secondaryActions above) always calls track() itself
            // analytics-exempt
            <button
              key={action.key}
              className={`${styles.toolbarButton}${action.extraClass ? ` ${action.extraClass}` : ''}`}
              onClick={() => { action.handler(); setMobileOverflowOpen(false); }}
              aria-label={action.ariaLabel}
              title={action.title}
            >
              {action.icon} {action.label}
            </button>
          ))}
          {renderUploadButtons()}
        </div>
      )}
      <ScrollHint visible={scrollHint.visible} route={scrollHint.route} onDismiss={scrollHint.dismiss} />
      {scrollPanel && (
        <ScrollingPanel
          variant={scrollPanel}
          override={scrollOverride}
          onOverrideChange={handleScrollOverrideChange}
          effectiveTarget={effectiveScroll.target}
          gestureScrollEnabled={gestureScrollEnabled}
          onGestureScrollChange={scrollSettings.setGestureScroll}
          onClose={closeScrollPanel}
          onOpenFull={openScrollFullPanel}
          openerRef={scrollChipRef}
          renderAsOverlay={panelAsOverlay}
          maxHeight={panelMaxHeight}
        />
      )}
      <div
        className={styles.terminal}
        ref={terminalContainerRef}
        {...dropHandlers}
        onPasteCapture={handleKeyboardPaste}
        data-testid="terminal-drop-zone"
      >
        {isDragOver && (
          <div className={styles.dropZoneOverlay} aria-hidden="true" data-testid="drop-zone-overlay">
            <span className={styles.dropZoneLabel}>Drop to attach</span>
          </div>
        )}
        {filterOpen && <TerminalOutputFilter getLines={getFilterLines} onClose={() => setFilterOpen(false)} />}
        {showReconnectBanner && !isHardFailed && (
          <div
            className={styles.reconnectingBanner}
            role="status"
            aria-live="polite"
            aria-label="Reconnecting"
          >
            Reconnecting terminal…
          </div>
        )}
        {isHardFailed && (
          <div className={styles.hardFailedBanner} role="alert">
            {isWorktreeMissingError(error) ? (
              <>
                This session&apos;s working directory no longer exists (its git worktree may
                have been deleted).{" "}
                <button onClick={handleRetryNow} disabled={isRetryingSession}>
                  {isRetryingSession ? "Retrying…" : "Retry now"}
                </button>
              </>
            ) : isSessionRetiredError(error) ? (
              <>
                This session is paused, crashed or archived. Resume it, then{" "}
                <button onClick={reconnectViaHook}>reconnect</button>.
              </>
            ) : (
              <>Connection lost — <button onClick={reconnectViaHook}>Retry</button></>
            )}
          </div>
        )}
        {isVisible !== false && isLoadingInitialContent && (
          <div className={styles.loadingOverlay}>
            <div className={styles.loadingSpinner} />
            <div className={styles.loadingText}>
              {isWaitingForStableSize
                ? "Initializing terminal..."
                : !isConnected && !isInitialScrollbackDoneRef.current
                  ? "Starting session..."
                  : "Loading terminal content..."}
            </div>
          </div>
        )}
        {!isLoadingInitialContent && !isConnected && (connectionAttempts >= 5 || isServerUnreachable) && (
          <div className={styles.unavailableOverlay}>
            <div className={styles.unavailableIcon}>⚠</div>
            <div className={styles.unavailableText}>{isServerUnreachable ? "Server unreachable" : "Terminal unavailable"}</div>
            <div className={styles.unavailableSubtext}>
              {isServerUnreachable ? "Still retrying in the background" : "Could not connect to terminal session"}
            </div>
          </div>
        )}
        {/* Task 4.2.1 — Non-blocking resizing overlay (R1.4).
            Shown while the server waits for tmux quiescence after a window resize.
            pointer-events: none (set in CSS) allows continued interaction. */}
        {terminalState === 'RESIZING' && (
          <div
            className={styles.resizingOverlay}
            role="status"
            aria-label="Terminal resizing"
          >
            <span className={styles.resizingSpinner} />
          </div>
        )}
        {/* Story 1.4.5 — loading pill unconditionally clears before any outcome
            renders below, so it never overlaps the banner/no-more-history line. */}
        <ScrollLoadingPill
          visible={pillState.visible}
          stalled={pillState.stalled}
          program={pillState.program}
          onCancel={handleCancelScrollLoading}
        />
        {tooManyViewers && (
          <div className={styles.noMoreHistoryLine} role="status" aria-live="polite" data-testid="scroll-too-many-viewers">
            Showing terminal history: this session is open in more than one tab.
          </div>
        )}
        {/* Story 1.4.2 */}
        <ScrollSourceIndicator program={appScrollbackState.program} visible={appScrollbackState.active} />
        {/* Story 1.4.4 (Task 1.4.4b) — scoped to the AT_TOP outcome only; the
            pre-existing tmux-native exhaustion case renders nothing, unchanged. */}
        {atTopVisible && (
          <div
            className={styles.noMoreHistoryLine}
            role="status"
            aria-live="polite"
            data-testid="no-more-app-history"
          >
            No more history available
          </div>
        )}
        {/* Story 3 (Task 3.4) — the pooled terminal instance docks here; keep it a plain,
            otherwise-childless node (the pool appends/removes its host imperatively). The
            loadingOverlay above covers this area while isLoadingInitialContent=true. */}
        <div ref={dockRef} className={poolStyles.dockAnchor} />
        {jumpTerminal?.buffer?.active && (
          <JumpToLatestMount
            terminal={jumpTerminal}
            route={effectiveScroll.target}
            netPagesUp={netPagesUp}
            connectionEpoch={connectionEpoch}
            sendData={deliverTerminalData}
            isInputBusy={isInputChunking}
            gestureActive={gestureActive}
            getContainer={getTouchSurface}
          />
        )}
      </div>
      {/* Story 2.3 — InputDropBadge is `position: fixed` and portal-rendered
          to document.body (modeled on XtermTerminal's `copiedToast`), unlike
          the absolutely-positioned overlays above that live inside
          styles.terminal — rendering it as a sibling here (not nested inside
          that container) avoids clipping/mispositioning it. See design/ux.md
          §Step 4 item 1. */}
      <InputDropBadge count={dropEpisode.count} episodeSeq={dropEpisode.seq} />
      {/* Story 1.4.3 — Blocked-outcome toast (design/ux.md Surface 3). Portal-
          rendered to document.body, matching InputDropBadge's fixed-position
          toast pattern, since it's meant to sit at the bottom of the viewport
          regardless of the terminal pane's own overflow/positioning context. */}
      {blockedToast && typeof document !== "undefined" && createPortal(
        <div
          key={blockedToast.seq}
          className={styles.blockedToast}
          role="status"
          aria-live="polite"
          data-testid="scroll-blocked-toast"
          data-blocked-reason={ScrollBlockedReason[blockedToast.reason]}
        >
          <span>⚠ {blockedToastCopy(blockedToast.reason, blockedToast.program)}</span>
          <button
            type="button"
            className={styles.blockedToastButton}
            onClick={dismissBlockedToast}
            data-testid="scroll-blocked-toast-dismiss"
          >
            Got it
          </button>
        </div>,
        document.body
      )}
      {/* Mobile keyboard toolbar — Termux-compatible extra-keys layout.
          Row 1: ESC / ^C HOME ↑ END PGUP ^… (touch: shows row 3)
          Row 2: TAB SHIFT CTRL ← ↓ → ALT PGDN
          Row 3: -  ^Z  ^L  ^R  ^W  ^U  ^D  (direct Ctrl sequences, no sticky needed)
          CTRL and ALT are sticky: tap to arm, next key fires the modified sequence. */}
      {mobileChrome.fragment}
      {isKeyboardVisible && !readOnly && (
        <div className={styles.mobileKeyboard} data-testid="mobile-key-row">
          <div className={styles.mobileKeyRow}>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b'); }} aria-label="Escape" data-testid="mobile-key">Esc</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('/'); }} aria-label="Forward slash" data-testid="mobile-key">/</button>
            <button className={`${styles.mobileKey} ${styles.mobileKeyCtrlC}`} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x03'); }} aria-label="Ctrl+C (interrupt)" title="Interrupt (Ctrl+C)" data-testid="mobile-key">^C</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[H'); }} aria-label="Home" data-testid="mobile-key">Home</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[A'); }} aria-label="Up arrow" data-testid="mobile-key">↑</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[F'); }} aria-label="End" data-testid="mobile-key">End</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendToolbarPageKey("up"); }} aria-label="Page up" data-testid="mobile-key">PgUp</button>
            <button className={`${styles.mobileKey} ${styles.mobileKeyMore} ${ctrlKeysShown ? styles.mobileKeyActive : ''}`} onPointerDown={(e) => { e.preventDefault(); setCtrlKeysShown(p => !p); }} aria-label="More Ctrl keys" aria-expanded={ctrlKeysShown} data-testid="mobile-key">^…</button>
          </div>
          <div className={styles.mobileKeyRow}>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\t'); }} aria-label="Tab" data-testid="mobile-key">Tab</button>
            <button
              className={`${styles.mobileKey} ${shiftActive ? styles.mobileKeyActive : ''}`}
              onPointerDown={(e) => { e.preventDefault(); setShiftActive(p => !p); setCtrlActive(false); setAltActive(false); }}
              aria-label={shiftActive ? 'Shift active — press next key' : 'Shift modifier'}
              aria-pressed={shiftActive}
              data-testid="mobile-key"
            >
              Shift
            </button>
            <button
              className={`${styles.mobileKey} ${ctrlActive ? styles.mobileKeyActive : ''}`}
              onPointerDown={(e) => { e.preventDefault(); setCtrlActive(p => !p); setAltActive(false); setShiftActive(false); }}
              aria-label={ctrlActive ? 'Ctrl active — press next key' : 'Control modifier'}
              aria-pressed={ctrlActive}
              data-testid="mobile-key"
            >
              Ctrl
            </button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[D'); }} aria-label="Left arrow" data-testid="mobile-key">←</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[B'); }} aria-label="Down arrow" data-testid="mobile-key">↓</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('\x1b[C'); }} aria-label="Right arrow" data-testid="mobile-key">→</button>
            <button
              className={`${styles.mobileKey} ${altActive ? styles.mobileKeyActive : ''}`}
              onPointerDown={(e) => { e.preventDefault(); setAltActive(p => !p); setCtrlActive(false); setShiftActive(false); }}
              aria-label={altActive ? 'Alt active — press next key' : 'Alt modifier'}
              aria-pressed={altActive}
              data-testid="mobile-key"
            >
              Alt
            </button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendToolbarPageKey("down"); }} aria-label="Page down" data-testid="mobile-key">PgDn</button>
          </div>
          <div className={`${styles.mobileKeyRow} ${styles.mobileKeyExtraRow}`} data-expanded={ctrlKeysShown}>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); sendKey('-'); }} aria-label="Hyphen" data-testid="mobile-key">-</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x1a'); }} aria-label="Ctrl+Z (suspend)" title="Suspend (Ctrl+Z)" data-testid="mobile-key">^Z</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x0c'); }} aria-label="Ctrl+L (clear screen)" title="Clear screen (Ctrl+L)" data-testid="mobile-key">^L</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x12'); }} aria-label="Ctrl+R (reverse search)" title="Reverse search (Ctrl+R)" data-testid="mobile-key">^R</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x17'); }} aria-label="Ctrl+W (delete word)" title="Delete word (Ctrl+W)" data-testid="mobile-key">^W</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x15'); }} aria-label="Ctrl+U (delete line)" title="Delete line (Ctrl+U)" data-testid="mobile-key">^U</button>
            <button className={styles.mobileKey} onPointerDown={(e) => { e.preventDefault(); setCtrlActive(false); setAltActive(false); handleTerminalData('\x04'); }} aria-label="Ctrl+D (EOF)" title="EOF / logout (Ctrl+D)" data-testid="mobile-key">^D</button>
          </div>
        </div>
      )}
    </div>
  );
}
