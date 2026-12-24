"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { QueueListTray } from "./QueueListTray";
import { QueueLiveRegion } from "./QueueLiveRegion";
import { QueueUndoSnackbar } from "./QueueUndoSnackbar";
import type { WriteGate } from "./queueFeedback";
import { focusRowSoon, type useQueueDecisions } from "./useQueueDecisions";
import type { useRovingRows } from "./useRovingRows";

type Roving = ReturnType<typeof useRovingRows>;
type Queue = ReturnType<typeof useQueueDecisions>;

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
  /** Adds the phone tray. */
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
