"use client";
// +feature: review-queue

import { useCallback, useEffect, useRef, useState } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import type { QueueDensityMode } from "@/lib/features/reviewQueueFlags";
import { consumeResolvedHere } from "./queueFeedback";
import { askKey } from "./reviewRowFields";
import { decisionKey, useDecisionRunner } from "./useDecisionRunner";
import { useSkipUndo, type SkipNotice } from "./useSkipUndo";

const ELSEWHERE_NOTICE_MS = 6000;
const NO_IDS: ReadonlySet<string> = new Set();

export function focusRowSoon(sessionId: string | undefined): void {
  if (!sessionId) return;
  const testId = `review-item-${sessionId}`;
  requestAnimationFrame(() => {
    const row = Array.from(document.querySelectorAll<HTMLElement>('[data-testid^="review-item-"]')).find((el) => el.dataset.testid === testId);
    row?.focus();
  });
}

interface UseQueueDecisionsOptions {
  density: QueueDensityMode;
  /** The whole live queue, unfiltered. */
  allItems: ReviewItem[];
  /** The single-item skip write (acknowledge, or the page's override). */
  skipSession: (sessionId: string) => Promise<void>;
  acknowledgeSession: (sessionId: string) => unknown;
  onAcknowledged?: (sessionId: string) => void;
  approveRequest: (approvalId: string) => Promise<void>;
  denyRequest: (approvalId: string) => Promise<void>;
}

/** Decisions and undoable skips made from this window, and what it has already resolved itself. */
export function useQueueDecisions(opts: UseQueueDecisionsOptions) {
  const { density, allItems } = opts;
  const decisions = useDecisionRunner();
  const locallyResolved = useRef(new Set<string>());
  // The ask each skipped row had when Skip was pressed: acknowledging is by session, so a different ask
  // that arrived during the Undo window must be left in the queue, not swallowed.
  const skippedAsks = useRef(new Map<string, string>());
  // Context callbacks and items as of the latest render, for work that settles later.
  const live = useRef(opts);
  live.current = opts;

  const skipUndo = useSkipUndo({
    commit: async (batch) => {
      const current = new Map(allItems.map((i) => [i.sessionId, askKey(i)]));
      const ids = batch.filter((id) => !current.has(id) || current.get(id) === skippedAsks.current.get(id));
      // Marked before the write: the store may drop the row before the call resolves, and that is not "elsewhere".
      const failed: string[] = [];
      ids.forEach((id) => locallyResolved.current.add(id));
      await Promise.all(ids.map((id) => live.current.skipSession(id).catch(() => { failed.push(id); locallyResolved.current.delete(id); })));
      return { failed };
    },
    isQueued: (id) => allItems.some((i) => i.sessionId === id),
  });

  const hiddenIds = density === "dense" ? skipUndo.hiddenIds : NO_IDS;
  const withoutSkipped = useCallback(
    (list: ReviewItem[]) =>
      hiddenIds.size === 0
        ? list
        : list.filter((item) => !(hiddenIds.has(item.sessionId) && skippedAsks.current.get(item.sessionId) === askKey(item))),
    [hiddenIds]
  );

  /** One batch with one Undo. */
  const skipRows = (rows: ReviewItem[]) => {
    rows.forEach((it) => skippedAsks.current.set(it.sessionId, askKey(it)));
    skipUndo.skip(rows.map((it) => it.sessionId));
  };

  // The Skip button unmounts with its row, so hand focus to the neighbour before the row leaves.
  const skipDenseRow = (row: ReviewItem, visible: ReviewItem[]) => {
    const at = visible.findIndex((i) => i.sessionId === row.sessionId);
    focusRowSoon((visible[at + 1] ?? visible[at - 1])?.sessionId);
    skipRows([row]);
  };

  const runDecision = (sessionId: string, approvalId: string, verdict: "approve" | "deny") =>
    decisions.run(decisionKey(sessionId, approvalId), async () => {
      locallyResolved.current.add(sessionId);
      const { approveRequest, denyRequest } = live.current;
      await (verdict === "approve" ? approveRequest : denyRequest)(approvalId)
        .catch((err: unknown) => { locallyResolved.current.delete(sessionId); throw err; });
    }, () => {
      // A newer approval raised on this session meanwhile is a different ask; this decision must not acknowledge it away.
      const now = live.current.allItems.find((i) => i.sessionId === sessionId)?.metadata?.["pending_approval_id"];
      if (now && now !== approvalId) return;
      void live.current.acknowledgeSession(sessionId);
      live.current.onAcknowledged?.(sessionId);
    });

  // Items that leave the queue without this window acting on them were handled elsewhere; say so once.
  const knownIds = useRef<Set<string> | null>(null);
  const [elsewhere, setElsewhere] = useState<SkipNotice | null>(null);
  useEffect(() => {
    if (density !== "dense") return;
    const now = new Set(allItems.map((i) => i.sessionId));
    const before = knownIds.current;
    knownIds.current = now;
    if (!before) return;
    const gone = [...before].filter((id) => !now.has(id) && !locallyResolved.current.has(id) && !consumeResolvedHere(id));
    for (const id of before) if (!now.has(id)) locallyResolved.current.delete(id);
    if (gone.length > 0) setElsewhere({ kind: "elsewhere", count: gone.length });
  }, [allItems, density]);
  useEffect(() => {
    if (!elsewhere) return;
    const t = setTimeout(() => setElsewhere(null), ELSEWHERE_NOTICE_MS);
    return () => clearTimeout(t);
  }, [elsewhere]);

  return { decisions, skipUndo, locallyResolved, runDecision, skipRows, skipDenseRow, withoutSkipped, elsewhere, setElsewhere };
}
