// +feature: notification-toast-stack
"use client";

import type { ReactNode } from "react";
import { useCallback, useEffect, useMemo, useRef, useState, useSyncExternalStore } from "react";
import { NotificationToast } from "@/components/ui/NotificationToast";
import {
  deckPlacement,
  chipRow,
  overflowChip,
  deckHeader,
  deckAction,
  undoBar,
  undoAction,
  deckBehindTray,
  deckBesideTray,
} from "@/components/ui/NotificationToast.css";
import { useDeckViewport } from "@/lib/contexts/deckViewportContext";
import { useNotificationState, useNotificationCommands } from "@/lib/contexts/notificationContexts";
import { useNotificationConnectivity } from "@/lib/hooks/useNotificationConnectivity";
import { useAnnounce } from "@/lib/hooks/useAnnounce";
import { useAuditLog } from "@/lib/hooks/useAuditLog";
import type { ToastTimerRegistry } from "@/lib/hooks/useToastTimers";
import { MOVE_UNDO_TIMER_ID } from "@/lib/contexts/toastTray";
import { getQueueTrayHeight, getStackTopOffset, subscribeQueueTrayHeight, subscribeStackTopOffset } from "@/lib/utils/toastDock";
import { hasQueueTraySlot, setQueueTraySlot } from "@/lib/utils/queueTraySlot";
import { readTerminalCursor } from "@/lib/terminal/cursorRect";
import { bottomRightFootprint, deckAnchor, type DeckAnchor } from "@/components/ui/toastDeckAnchor";
import { BELL_SETTINGS_EVENT, readFloatingBell, readPinnedCollapseMs } from "@/lib/utils/deckSettings";
import { TrayEntryChip } from "@/components/ui/TrayHandle";
import { trayAffordanceVariant } from "@/components/ui/trayVariant";
import {
  isPinned,
  partitionToasts,
  toastAutoCloseMs,
  toastCapFor,
} from "@/lib/notification-policy";
import type { NotificationData } from "@/lib/types/notification";

const EXIT_ANIMATION_MS = 300;

interface ToastStackProps {
  timers: ToastTimerRegistry;
}

interface ToastSlotProps {
  notification: NotificationData;
  timers: ToastTimerRegistry;
  onRemove: (id: string) => void;
  /** Phone deck: a pinned card with no interaction collapses to a chip so it cannot cover the terminal for long. */
  collapsible?: boolean;
  offlineReason?: string;
}

/**
 * One toast and its timers. Every timer goes through the registry so the stack,
 * and not the card, decides when a toast closes, minimizes or exits.
 */
function ToastSlot({ notification, timers, onRemove, collapsible = false, offlineReason }: ToastSlotProps) {
  const { id } = notification;
  // The audit-log object is new every render; a ref keeps timer effects from restarting.
  const auditLog = useAuditLog();
  const auditLogRef = useRef(auditLog);
  auditLogRef.current = auditLog;
  const [presented, setPresented] = useState(false);
  const [exiting, setExiting] = useState(false);
  const [collapsed, setCollapsed] = useState(false);
  // Once the user expands a collapsed card it stays open: no collapse loop.
  const expandedByUser = useRef(false);
  // True while an Approve or Deny is in flight or its confirm step is open (set by the card).
  const [busy, setBusy] = useState(false);
  // An Approve or Deny that failed keeps the toast up until it is resolved.
  const [actionFailed, setActionFailed] = useState(false);
  const closingRef = useRef(false);
  const pinned = isPinned(notification) || actionFailed;

  const requestClose = useCallback(
    ({ acknowledge = false, timedOut = false }: { acknowledge?: boolean; timedOut?: boolean } = {}) => {
      if (closingRef.current) return;
      closingRef.current = true;
      setExiting(true);
      // Only a person dismissing is an audit event; logging every auto-close costs one RPC per toast with no input.
      if (!timedOut) auditLogRef.current.logNotificationDismissed(id, notification.sessionId);
      timers.register(id, "exit", EXIT_ANIMATION_MS, () => {
        notification.onDismiss?.();
        if (acknowledge) notification.onAcknowledge?.();
        onRemove(id);
      });
    },
    [id, notification, onRemove, timers],
  );

  const onPresent = useCallback(() => {
    setPresented(true);
    return () => setPresented(false);
  }, []);

  useEffect(() => {
    if (!presented) return;
    // A pinned decision is never timed out: it leaves only by an explicit action
    // (the tray keeps it either way).
    if (pinned) return;
    const autoClose = toastAutoCloseMs(notification.notificationType);
    if (autoClose > 0) timers.register(id, "close", autoClose, () => requestClose({ timedOut: true }));
    return () => timers.cancel(id, "close");
  }, [presented, pinned, id, notification.notificationType, requestClose, timers]);

  useEffect(() => {
    if (!presented || !collapsible || !pinned || collapsed || busy || expandedByUser.current) return;
    const collapseMs = readPinnedCollapseMs();
    if (collapseMs === null) return;
    timers.register(id, "collapse", collapseMs, () => setCollapsed(true));
    return () => timers.cancel(id, "collapse");
  }, [presented, collapsible, pinned, collapsed, busy, id, timers]);

  useEffect(() => () => timers.cancel(id), [id, timers]);

  // Hover and keyboard focus hold this toast's timers; the remaining time is kept.
  // A touch tap is neither: it leaves the card "hovered" and focused until the next tap
  // elsewhere, which would hold the pinned-card collapse indefinitely on a phone.
  const touchFocus = useRef(false);
  const holdHandlers = useMemo(
    () => ({
      onPointerDown: (e: React.PointerEvent) => {
        touchFocus.current = e.pointerType === "touch";
      },
      onPointerEnter: (e: React.PointerEvent) => e.pointerType !== "touch" && timers.pause(id, "hover"),
      onPointerLeave: () => timers.resume(id, "hover"),
      onFocus: () => !touchFocus.current && timers.pause(id, "focus"),
      onBlur: () => {
        touchFocus.current = false;
        timers.resume(id, "focus");
      },
    }),
    [id, timers],
  );

  return (
    <NotificationToast
      notification={notification}
      stacked
      compact={collapsible}
      offlineReason={offlineReason}
      collapsed={collapsed}
      onExpandCollapsed={() => {
        expandedByUser.current = true;
        setCollapsed(false);
      }}
      onBusyChange={setBusy}
      onActionFailed={() => setActionFailed(true)}
      holdHandlers={holdHandlers}
      exiting={exiting}
      onClose={requestClose}
      onPresent={onPresent}
    />
  );
}

/** Speaks each newly arrived toast once; the Announcer coalesces bursts and owns the live regions. */
function useAnnounceArrivals(toasts: NotificationData[]) {
  const { announce, announceArrival } = useAnnounce();
  const seen = useRef<Set<string>>(new Set());

  useEffect(() => {
    const current = new Set(toasts.map((n) => n.id));
    for (const n of toasts) {
      if (seen.current.has(n.id)) continue;
      seen.current.add(n.id);
      const isReceipt = n.notificationType === "undo" || n.metadata?.actionToastKey !== undefined;
      if (isReceipt) {
        announce(n.message, n.notificationType === "error" ? "assertive" : "polite", n.id);
      } else {
        announceArrival({ title: n.title || n.sessionName || n.message, pinned: isPinned(n) });
      }
    }
    seen.current.forEach((id) => current.has(id) || seen.current.delete(id));
  }, [toasts, announce, announceArrival]);
}

interface DeckProps {
  toasts: NotificationData[];
  timers: ToastTimerRegistry;
  onRemove: (id: string) => void;
  onOpenTray: () => void;
}

const MOVE_ALL_LABEL = "Move all notifications to tray";
const ANCHOR_POLL_MS = 250;
// The right inset leaves room for the 44px tray handle on the edge.
const DESKTOP_DECK = { width: 360, inset: { right: 60, bottom: 24 }, fallbackHeight: 120 };

/**
 * Deck controls must not pull focus off the terminal: a mousedown on a button
 * would blur xterm's textarea (and, on a phone, collapse the soft keyboard).
 */
const keepTerminalFocus = { onMouseDown: (e: React.MouseEvent) => e.preventDefault() };

/**
 * Desktop overlap guard (TD-15): re-reads the xterm cursor a few times a second
 * while a deck is showing and moves the deck to the top-right anchor whenever
 * its bottom-right footprint would cover the cursor cell.
 */
function useDesktopDeckAnchor(enabled: boolean, deckRef: React.RefObject<HTMLDivElement | null>): DeckAnchor {
  const [anchor, setAnchor] = useState<DeckAnchor>("bottom-right");
  useEffect(() => {
    if (!enabled) return;
    const check = () => {
      const deck = deckRef.current;
      const footprint = bottomRightFootprint(
        { width: window.innerWidth, height: window.innerHeight },
        { width: DESKTOP_DECK.width, height: deck?.offsetHeight || DESKTOP_DECK.fallbackHeight },
        DESKTOP_DECK.inset,
      );
      setAnchor(deckAnchor(readTerminalCursor(), footprint));
    };
    check();
    const interval = setInterval(check, ANCHOR_POLL_MS);
    return () => clearInterval(interval);
  }, [enabled, deckRef]);
  return enabled ? anchor : "bottom-right";
}

/** "Moved N notifications to the tray - Undo" (Undo restores exactly that batch), paused while hovered or focused so it cannot vanish under a tap. */
function UndoBar({ count, timers, onUndo }: { count: number; timers: ToastTimerRegistry; onUndo: () => void }) {
  const pause = (reason: string) => timers.pause(MOVE_UNDO_TIMER_ID, reason);
  const resume = (reason: string) => timers.resume(MOVE_UNDO_TIMER_ID, reason);
  // Release any hold when the bar goes away, so the next window cannot start paused.
  useEffect(
    () => () => {
      timers.resume(MOVE_UNDO_TIMER_ID, "hover");
      timers.resume(MOVE_UNDO_TIMER_ID, "focus");
    },
    [timers],
  );
  return (
    <div
      className={undoBar}
      data-testid="toast-undo-bar"
      onPointerEnter={() => pause("hover")}
      onPointerLeave={() => resume("hover")}
      onFocus={() => pause("focus")}
      onBlur={() => resume("focus")}
    >
      <span>{`Moved ${count} ${count === 1 ? "notification" : "notifications"} to the tray`}</span>
      <button
        type="button"
        className={undoAction}
        data-testid="toast-undo-move"
        onClick={onUndo}
        {...keepTerminalFocus}
      >
        Undo
      </button>
    </div>
  );
}

const subscribeBellSettings = (cb: () => void) => {
  window.addEventListener(BELL_SETTINGS_EVENT, cb);
  return () => window.removeEventListener(BELL_SETTINGS_EVENT, cb);
};

function useFloatingBellEnabled(): boolean {
  return useSyncExternalStore(subscribeBellSettings, readFloatingBell, () => false);
}

/** Hands the deck element to the detail tray, which renders it in its slot; renders nothing itself. */
function TraySlotPublisher({ children }: { children: ReactNode }) {
  useEffect(() => setQueueTraySlot(children));
  // Clear what we showed, but never re-mark the slot mounted after the tray itself has gone.
  useEffect(() => () => { if (hasQueueTraySlot()) setQueueTraySlot(null); }, []);
  return null;
}

/** The capped deck: at most `cap` cards and a "+N more" chip for the rest. */
function Deck({ toasts, timers, onRemove, onOpenTray }: DeckProps) {
  const viewport = useDeckViewport();
  const { isOffline } = useNotificationConnectivity();
  const { movedToTray, isPanelOpen } = useNotificationState();
  const { moveAllToTray, undoMoveToTray } = useNotificationCommands();
  const onPhone = !viewport.isInnerScreen;
  const hasSlot = useSyncExternalStore(subscribeQueueTrayHeight, hasQueueTraySlot, () => false);
  // In the detail tray's strip the deck is always the one-line entry: cards there would squeeze the terminal.
  const inTray = onPhone && hasSlot;
  const cap = inTray ? 0 : toastCapFor(viewport);
  const { visible, overflow, pinnedCount } = partitionToasts(toasts, cap);
  const topOffset = useSyncExternalStore(subscribeStackTopOffset, getStackTopOffset, () => null);
  const trayHeight = useSyncExternalStore(subscribeQueueTrayHeight, getQueueTrayHeight, () => 0);
  const deckRef = useRef<HTMLDivElement>(null);
  const hasContent = visible.length > 0 || overflow > 0 || movedToTray !== null;
  const desktopAnchor = useDesktopDeckAnchor(!onPhone && hasContent, deckRef);
  // A page with no terminal floats the entry above the bottom nav (the dock's own placement), but
  // the entry still says the same thing: overflow, keyboard chip or the resting bell.
  const liveContent = trayAffordanceVariant(overflow, toasts.length, viewport.isVirtualKeyboardOpen, true);
  const undoShowing = movedToTray !== null;
  // Once the phone entry has said something it never disappears (TH-7, TH-8); it rests as the bell.
  const [phoneEntryShown, setPhoneEntryShown] = useState(false);
  if (onPhone && !phoneEntryShown && (undoShowing || liveContent !== "none")) setPhoneEntryShown(true);
  // The opt-in floating TrayHandle is the single entry while it is on and the keyboard is closed (TH-7).
  const floatingHandleIsEntry = useFloatingBellEnabled() && !viewport.isVirtualKeyboardOpen;
  const keepsEntry = onPhone && phoneEntryShown && !floatingHandleIsEntry;
  if (!hasContent && !keepsEntry) return null;

  // Phone: above the queue action tray when one is mounted (never over Approve/Deny or Prev/Next); else the top
  // dock under the session tab row when one is published, else above the bottom nav.
  let placement: keyof typeof deckPlacement | "mobileInTray";
  if (!onPhone) placement = desktopAnchor === "top-right" ? "desktopTopRight" : "desktop";
  else if (inTray) placement = "mobileInTray";
  else if (trayHeight > 0) placement = "mobileAboveTray";
  else placement = topOffset !== null ? "mobileTop" : "mobileBottom";
  // With the keyboard open the cap is 0: one 40px strip with a verb, "Open tray - M need you".
  const needYou = `${pinnedCount} ${pinnedCount === 1 ? "needs" : "need"} you`;
  const chipText =
    cap === 0
      ? `Open tray - ${pinnedCount > 0 ? needYou : `${toasts.length} notification${toasts.length === 1 ? "" : "s"}`}`
      : `+${overflow} more`;
  const chipLabel = cap === 0 ? chipText : `${overflow} more notifications, open tray`;

  const moveAll = (
    <button
      type="button"
      className={deckAction}
      data-testid="toast-move-all-to-tray"
      aria-label={MOVE_ALL_LABEL}
      onClick={() => moveAllToTray()}
      {...keepTerminalFocus}
    >
      Move all to tray ({toasts.length})
    </button>
  );
  // Not with the keyboard open: the strip is the only deck control then.
  const showMoveAll = toasts.length >= 2 && cap > 0;
  const undo = movedToTray ? <UndoBar count={movedToTray.count} timers={timers} onUndo={undoMoveToTray} /> : null;

  const entryContent = liveContent === "none" && keepsEntry ? "bell" : liveContent;

  const deck = (
    <div
      ref={deckRef}
      className={`${placement === "mobileInTray" ? "" : deckPlacement[placement]} ${isPanelOpen ? (onPhone ? deckBehindTray : deckBesideTray) : ""}`}
      data-testid="toast-stack"
      data-placement={placement}
      data-gesture-ignore
    >
      {/* Desktop: one header slot, holding either the bulk control or its undo. */}
      {!onPhone && (undo ?? (showMoveAll ? <div className={deckHeader}>{moveAll}</div> : null))}
      {/* Phone: the entry (overflow row, keyboard chip or undo) sits at the dock anchor; the undo replaces it in place. */}
      {onPhone && (!undo && !showMoveAll && entryContent === "none" ? null : (
        <div className={chipRow}>
          {!undo && showMoveAll && moveAll}
          <TrayEntryChip content={entryContent} chipText={chipText} chipLabel={chipLabel} undo={undo} onOpen={onOpenTray} />
        </div>
      ))}
      {visible.map((notification) => (
        <ToastSlot
          key={notification.id}
          notification={notification}
          timers={timers}
          onRemove={onRemove}
          collapsible={onPhone}
          offlineReason={isOffline ? "Offline" : undefined}
        />
      ))}
      {/* Desktop: the "+N more" chip stays under the cards; the handle and header bell are the other entries. */}
      {!onPhone && overflow > 0 && (
        <div className={chipRow}>
          <button
            type="button"
            className={overflowChip}
            data-testid="toast-overflow-chip"
            aria-label={chipLabel}
            onClick={onOpenTray}
            {...keepTerminalFocus}
          >
            {chipText}
          </button>
        </div>
      )}
    </div>
  );
  return inTray ? <TraySlotPublisher>{deck}</TraySlotPublisher> : deck;
}

/**
 * Renders the active toasts. The provider owns the queue and the timer registry;
 * this owns presentation, per-toast timers and the cap.
 */
export function ToastStack({ timers }: ToastStackProps) {
  const { notifications, isPanelOpen } = useNotificationState();
  const { removeNotification, togglePanel } = useNotificationCommands();
  useAnnounceArrivals(notifications);

  // An open tray holds every toast timer; closing it resumes them with time preserved.
  useEffect(() => {
    if (isPanelOpen) timers.hold("tray-open");
    else timers.release("tray-open");
    return () => timers.release("tray-open");
  }, [isPanelOpen, timers]);

  return <Deck toasts={notifications} timers={timers} onRemove={removeNotification} onOpenTray={togglePanel} />;
}
