"use client";
// +feature: review-queue

import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { Button } from "@/components/ui/Button";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import { QueueDecisionActions } from "./QueueDecisionActions";
import { itemPositionLabel } from "./queueCounting";
import { decisionKey, type useDecisionRunner } from "./useDecisionRunner";
import type { WriteGate } from "./queueFeedback";
import * as styles from "./QueueListTray.css";

/** The phone layout (R1 V2): the tray replaces the in-row actions at this width and below. */
export const PHONE_LIST_QUERY = "(max-width: 900px)";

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
}

/**
 * Phone action tray for the list (R1 V2): Approve/Deny for a hook-backed approval, Skip and Open otherwise,
 * on the highlighted row, above the BottomNav. It reuses the row's decision runner, so per-ask identity,
 * write gating and Undo behave exactly as the in-row buttons do. Renders nothing above the phone width.
 */
export function QueueListTray({ items, activeId, gate, decisions, onDecide, onSkip, onOpen, onMove }: QueueListTrayProps) {
  const phone = useMediaQuery(PHONE_LIST_QUERY);
  const at = items.findIndex((i) => i.sessionId === activeId);
  const item = items[at];
  if (!phone || !item) return null;
  const approvalId = item.metadata?.["pending_approval_id"];
  const step = (by: number) => onMove(items[(at + by + items.length) % items.length].sessionId);
  const api = {
    gate,
    phase: decisions.phaseFor(decisionKey(item.sessionId, approvalId)),
    onApprove: () => approvalId && onDecide(item, approvalId, "approve"),
    onDeny: () => approvalId && onDecide(item, approvalId, "deny"),
    onSkip: () => onSkip(item),
    onRetry: () => decisions.retry(decisionKey(item.sessionId, approvalId)),
  };
  return (
    <>
      <div className={styles.spacer} aria-hidden="true" />
      <div className={styles.tray} role="region" aria-label="Actions for the highlighted item" data-testid="queue-list-tray" data-session-id={item.sessionId}>
        <p className={styles.label} data-testid="queue-list-tray-label">{`${itemPositionLabel(at + 1, items.length)} · ${item.sessionName}`}</p>
        <div className={styles.controls}>
          <Button intent="secondary" size="md" onClick={() => step(-1)} aria-label="Previous item" data-testid="queue-list-tray-prev">‹</Button>
          <div className={styles.actions}>
            <QueueDecisionActions item={item} api={api} />
            {!approvalId && <Button intent="secondary" size="md" onClick={() => onOpen(item.sessionId)} data-testid={`queue-open-${item.sessionId}`}>Open</Button>}
          </div>
          <Button intent="secondary" size="md" onClick={() => step(1)} aria-label="Next item" data-testid="queue-list-tray-next">›</Button>
        </div>
      </div>
    </>
  );
}
