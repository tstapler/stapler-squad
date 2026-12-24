"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { QueueListTray } from "./QueueListTray";
import { QueueLiveRegion } from "./QueueLiveRegion";
import { QueueUndoSnackbar } from "./QueueUndoSnackbar";
import type { WriteGate } from "./queueFeedback";
import { ReviewQueueRow } from "./ReviewQueueRow";
import { focusRowSoon, type useQueueDecisions } from "./useQueueDecisions";
import type { useRovingRows } from "./useRovingRows";

type Roving = ReturnType<typeof useRovingRows>;
type Queue = ReturnType<typeof useQueueDecisions>;

interface DenseQueueRowProps {
  item: ReviewItem;
  roving: Roving;
  /** Whether keyboard navigation sits on this row, used until a row has been focused. */
  isNavCurrent: boolean;
  autoResolvedRule?: string;
  focusedIdRef: { current: string | null };
  onOpen: (sessionId: string) => void;
  actions?: ReactNode;
}

export function DenseQueueRow({ item, roving, isNavCurrent, autoResolvedRule, focusedIdRef, onOpen, actions }: DenseQueueRowProps) {
  return (
    <ReviewQueueRow item={item} current={roving.activeId !== null ? roving.activeId === item.sessionId : isNavCurrent}
      onOpen={() => onOpen(item.sessionId)}
      roving={roving.getRowProps(item.sessionId)} autoResolvedRule={autoResolvedRule}
      focusedIdRef={focusedIdRef}
      actions={actions} />
  );
}

/** Announcements and the Undo snackbar; rendered above the header so Undo keeps its place in the tab order. */
export function DenseQueueAnnouncements({ roving, queue }: { roving: Roving; queue: Queue }) {
  const { skipUndo, elsewhere, setElsewhere } = queue;
  return (
    <>
      <QueueLiveRegion message={roving.announcement} version={roving.announcementVersion} />
      <QueueUndoSnackbar notice={skipUndo.notice ?? elsewhere} canUndo={skipUndo.canUndo} onUndo={() => focusRowSoon(skipUndo.undo()[0])}
        onDismiss={() => { skipUndo.dismiss(); setElsewhere(null); }} />
    </>
  );
}

interface DenseQueueBodyProps {
  /** The tiered list (or its empty state), shared with the legacy layout. */
  children: ReactNode;
  /** Adds the tray. The wrapper itself stays in both layouts so a flag flip does not remount the list. */
  dense: boolean;
  items: ReviewItem[];
  currentIndex: number;
  roving: Roving;
  queue: Queue;
  gate: WriteGate;
  autoResolvedRules: Record<string, string>;
  onOpen: (sessionId: string) => void;
}

/** The list area: the list, plus the phone tray in the dense layout. */
export function DenseQueueBody({ children, dense, items, currentIndex, roving, queue, gate, autoResolvedRules, onOpen }: DenseQueueBodyProps) {
  const { decisions, runDecision, skipDenseRow } = queue;
  return (
    <>
      {children}
      {dense && <QueueListTray items={items} activeId={roving.activeId ?? items[currentIndex]?.sessionId} gate={gate} decisions={decisions}
        onSkip={(it) => skipDenseRow(it, items)} onDecide={(it, id, v) => runDecision(it.sessionId, id, v)}
        onOpen={onOpen} onMove={focusRowSoon} autoResolvedRule={(id) => autoResolvedRules[id]} />}
    </>
  );
}
