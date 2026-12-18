"use client";

import { markResolvedHere, unmarkResolvedHere } from "./queueFeedback";
import { useCallback, useMemo, useRef } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { useApprovalsContext } from "@/lib/contexts/ApprovalsContext";
import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import type { QueueDetailConfig } from "./queueDetail";
import { selectQueueDetailMode, WIDE_DETAIL_QUERY } from "./queueDetailMode";
import { rowKind } from "./reviewRowFields";
import { decisionKey, useDecisionRunner, type DecisionPhase } from "./useDecisionRunner";
import { useQueueWriteGate } from "./useQueueWriteGate";

const IDLE: DecisionPhase = { phase: "idle" };

interface Args {
  enabled: boolean;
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
export function useQueueDetail({ enabled, item, nextTitle, onResolved, onSkip, onOpenTerminal }: Args) {
  const wide = useMediaQuery(WIDE_DETAIL_QUERY);
  const { approve, deny } = useApprovalsContext();
  const { acknowledgeSession, error, lastUpdatedAt, items } = useReviewQueueContext();
  const gate = useQueueWriteGate(!!error, lastUpdatedAt, enabled);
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
export function useOpensAskFirst(enabled: boolean): (candidate: ReviewItem | undefined) => boolean {
  const wide = useMediaQuery(WIDE_DETAIL_QUERY);
  return useCallback(
    (candidate) => enabled && !!candidate && selectQueueDetailMode(rowKind(candidate), wide) === "ask",
    [enabled, wide],
  );
}
