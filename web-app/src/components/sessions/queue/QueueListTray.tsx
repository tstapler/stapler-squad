"use client";
// +feature: review-queue

import { useCallback, useEffect, useRef } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { Button } from "@/components/ui/Button";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import { notifyQueueTrayHeightChanged } from "@/lib/utils/toastDock";
import { QueueDecisionActions } from "./QueueDecisionActions";
import { itemPositionLabel } from "./queueCounting";
import { selectRowFields } from "./reviewRowFields";
import { decisionKey, type useDecisionRunner } from "./useDecisionRunner";
import type { WriteGate } from "./queueFeedback";
import * as styles from "./QueueListTray.css";

/** The phone layout (R1 V2): the tray replaces the in-row actions at this width and below. */
export const PHONE_LIST_QUERY = "(max-width: 899px)";

/** Publishes the tray's outer box height so the phone toast deck (`mobileAboveTray`) docks above it instead of over Approve/Deny. */
export function usePublishTrayHeight() {
  const observer = useRef<ResizeObserver | null>(null);
  // The list tray and the detail tray can both be mounted (the detail is a modal over the list): the later one
  // restores the earlier one's value on unmount instead of clearing it.
  const previous = useRef("");
  return useCallback((el: HTMLDivElement | null) => {
    observer.current?.disconnect();
    observer.current = null;
    const root = document.documentElement;
    if (!el) {
      if (previous.current) root.style.setProperty("--queue-tray-height", previous.current);
      else root.style.removeProperty("--queue-tray-height");
      previous.current = "";
      notifyQueueTrayHeightChanged();
      return;
    }
    previous.current = root.style.getPropertyValue("--queue-tray-height");
    const update = () => {
      root.style.setProperty("--queue-tray-height", `${el.offsetHeight}px`);
      notifyQueueTrayHeightChanged();
    };
    update();
    if (typeof ResizeObserver === "undefined") return;
    observer.current = new ResizeObserver(update);
    observer.current.observe(el, { box: "border-box" });
  }, []);
}

interface QueueListTrayProps {
  items: ReviewItem[];
  /** The highlighted row the tray acts on. */
  activeId: string | undefined;
  gate: WriteGate;
  decisions: Pick<ReturnType<typeof useDecisionRunner>, "phaseFor" | "retry">;
  onDecide: (item: ReviewItem, approvalId: string, verdict: "approve" | "deny") => void;
  onSkip: (item: ReviewItem) => void;
  onOpen: (sessionId: string) => void;
  /** Moves the highlight (and focus) to another row. */
  onMove: (sessionId: string) => void;
  /** Rule name for a row shown disabled after auto-resolution: its decisions stay off here too. */
  autoResolvedRule?: (sessionId: string) => string | undefined;
}

/**
 * Phone action tray for the list (R1 V2): Approve/Deny for a hook-backed approval, Skip and Open otherwise,
 * on the highlighted row, above the BottomNav. It reuses the row's decision runner, so per-ask identity,
 * write gating and Undo behave exactly as the in-row buttons do. Renders nothing above the phone width.
 */
export function QueueListTray({ items, activeId, gate, decisions, onDecide, onSkip, onOpen, onMove, autoResolvedRule }: QueueListTrayProps) {
  const phone = useMediaQuery(PHONE_LIST_QUERY);
  const trayRef = usePublishTrayHeight();
  const focusFrames = useRef<number[]>([]);
  useEffect(() => () => focusFrames.current.forEach(cancelAnimationFrame), []);
  const at = items.findIndex((i) => i.sessionId === activeId);
  const item = items[at];
  if (!phone || !item) return null;
  const approvalId = item.metadata?.["pending_approval_id"];
  const rule = autoResolvedRule?.(item.sessionId);
  // Whatever the tray does, the row it acts on is brought on screen first, so the ask is never off-screen.
  const reveal = () => document.querySelector<HTMLElement>(`[data-testid="review-item-${item.sessionId}"]`)?.scrollIntoView?.({ block: "nearest" });
  const act = (fn: () => void) => () => { reveal(); fn(); };
  // The highlight follows focus, so step through the row and hand focus back to the pressed button.
  const step = (by: number) => (e: React.MouseEvent<HTMLButtonElement>) => {
    const button = e.currentTarget;
    onMove(items[(at + by + items.length) % items.length].sessionId);
    // Two frames: the highlight re-renders first, then focus returns to the pressed button.
    const first = requestAnimationFrame(() => {
      focusFrames.current.push(requestAnimationFrame(() => button.focus()));
    });
    focusFrames.current.push(first);
  };
  const fields = selectRowFields(item, Date.now());
  const api = {
    gate: rule ? { blocked: true, reason: `Auto-resolved by rule: ${rule}` } : gate,
    phase: decisions.phaseFor(decisionKey(item.sessionId, approvalId)),
    onApprove: act(() => approvalId && onDecide(item, approvalId, "approve")),
    onDeny: act(() => approvalId && onDecide(item, approvalId, "deny")),
    onSkip: act(() => onSkip(item)),
    onRetry: () => decisions.retry(decisionKey(item.sessionId, approvalId)),
  };
  return (
    <>
      <div className={styles.spacer} aria-hidden="true" />
      <div ref={trayRef} className={styles.tray} role="region" aria-label="Actions for the highlighted item" data-testid="queue-list-tray" data-session-id={item.sessionId}>
        <p className={styles.label} data-testid="queue-list-tray-label">{`${itemPositionLabel(at + 1, items.length)} · ${item.sessionName}`}</p>
        <p className={styles.ask} data-testid="queue-list-tray-ask">{[fields.severity?.label ?? (approvalId ? "Severity not recorded" : undefined), fields.ask.text].filter(Boolean).join(" · ")}</p>
        <div className={styles.controls}>
          <Button intent="secondary" size="md" onClick={step(-1)} aria-label="Previous item" data-testid="queue-list-tray-prev">‹</Button>
          <div className={styles.actions}>
            <QueueDecisionActions item={item} api={api} />
            {!approvalId && <Button intent="secondary" size="md" onClick={act(() => onOpen(item.sessionId))} data-testid={`queue-open-${item.sessionId}`}>Open</Button>}
          </div>
          <Button intent="secondary" size="md" onClick={step(1)} aria-label="Next item" data-testid="queue-list-tray-next">›</Button>
        </div>
      </div>
    </>
  );
}
