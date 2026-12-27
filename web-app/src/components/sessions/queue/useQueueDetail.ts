"use client";

import { markResolvedHere, unmarkResolvedHere, type WriteGate } from "./queueFeedback";
import { useCallback, useMemo, useRef } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { useApprovalsContext } from "@/lib/contexts/ApprovalsContext";
import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import type { QueueDetailConfig } from "./queueDetail";
import { selectQueueDetailMode } from "./queueDetailMode";
import { rowKind } from "./reviewRowFields";
import { decisionKey, useDecisionRunner, type DecisionPhase } from "./useDecisionRunner";

const IDLE: DecisionPhase = { phase: "idle" };

interface Args {
  enabled: boolean;
  /** Whether the viewport fits the right-hand detail pane (`WIDE_DETAIL_QUERY`), read once by the page. */
  wide: boolean;
  /** The page-level write gate, shared with the list so both read one ticking value. */
  gate: WriteGate;
  /** The queue entry behind the open detail; undefined for a session that is not in the queue. */
  item: ReviewItem | undefined;
  nextTitle?: string;
  /** Called once an approval decision landed or was already made elsewhere. */
  onResolved: (sessionId: string) => void;
  /** Skip from the detail: acknowledge and advance. */
  onSkip: () => void;
  onOpenTerminal: (sessionId: string) => void;
}

/** Config for the queue detail (dense layout), plus whether a queue item opens ask-first with no terminal. */
export function useQueueDetail({ enabled, wide, gate, item, nextTitle, onResolved, onSkip, onOpenTerminal }: Args) {
  const { approve, deny } = useApprovalsContext();
  const { acknowledgeSession, items } = useReviewQueueContext();
  const runner = useDecisionRunner();

  const queueItems = useRef(items);
  queueItems.current = items;

  const decide = useCallback((send: (approvalId: string) => Promise<void>) => {
    const approvalId = item?.metadata?.["pending_approval_id"];
    if (!item || !approvalId) return;
    // Marked before the send: the queue can drop the row before the call resolves. A failed send unmarks it.
    markResolvedHere(item.sessionId);
    runner.run(decisionKey(item.sessionId, approvalId), () => send(approvalId).catch((err: unknown) => {
      unmarkResolvedHere(item.sessionId);
      throw err;
    }), () => {
      // A newer approval on the same session (or a different open item) must not be acknowledged away by this one.
      const now = queueItems.current?.find((i) => i.sessionId === item.sessionId)?.metadata?.["pending_approval_id"];
      if (now && now !== approvalId) return;
      void acknowledgeSession(item.sessionId);
      onResolved(item.sessionId);
    });
  }, [item, runner, acknowledgeSession, onResolved]);

  const key = item ? decisionKey(item.sessionId, item.metadata?.["pending_approval_id"]) : "";
  const phase = item ? runner.phaseFor(key) : IDLE;
  const mode = enabled && item ? selectQueueDetailMode(rowKind(item), wide) : undefined;
  const config = useMemo<QueueDetailConfig | undefined>(() => {
    if (!mode || !item) return undefined;
    return {
      mode,
      item,
      nextTitle,
      onOpenTerminal: () => onOpenTerminal(item.sessionId),
      decisions: {
        gate, phase,
        onApprove: () => decide(approve),
        onDeny: () => decide(deny),
        onSkip: () => { markResolvedHere(item.sessionId); return onSkip(); },
        onRetry: () => runner.retry(key),
      },
    };
  }, [mode, item, key, nextTitle, onOpenTerminal, gate, phase, decide, approve, deny, onSkip, runner]);

  return config;
}

/**
 * True for a queue item that opens ask-first with no terminal. Such an open must not start a select-to-ready
 * sample: the sample would never complete, so it is stamped when the operator opens the terminal instead.
 */
export function useOpensAskFirst(enabled: boolean, wide: boolean): (candidate: ReviewItem | undefined) => boolean {
  return useCallback(
    (candidate) => enabled && !!candidate && selectQueueDetailMode(rowKind(candidate), wide) === "ask",
    [enabled, wide],
  );
}
