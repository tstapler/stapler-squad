"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { COPY, isAlreadyHandled } from "./queueFeedback";

export type DecisionPhase =
  | { phase: "idle" }
  | { phase: "pending" }
  /** Landed on the server; the row is about to leave, so the buttons stay off until it does. */
  | { phase: "sent" }
  | { phase: "failed"; message: string }
  | { phase: "handled"; message: string };

const IDLE: DecisionPhase = { phase: "idle" };
export const SENT_REARM_MS = 8000;

/**
 * Phase and retry state are per ask, not per session: a new approval raised on the same session starts idle
 * and a Retry can only replay the approval it was made for.
 */
export function decisionKey(sessionId: string, approvalId?: string): string {
  return approvalId ? `${sessionId}#${approvalId}` : sessionId;
}

interface Attempt {
  op: () => Promise<void>;
  onDone?: () => void;
}

/**
 * Runs one approval decision per session at a time: a second submit while one is in flight is ignored
 * (no double send), a failure keeps the item and offers a retry, and "already resolved" reads as calm
 * information with the item treated as done.
 */
export function useDecisionRunner() {
  const [phases, setPhases] = useState<Record<string, DecisionPhase>>({});
  const inflight = useRef(new Set<string>());
  const attempts = useRef(new Map<string, Attempt>());
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true; // re-armed: StrictMode runs cleanup then setup again
    return () => { mounted.current = false; };
  }, []);

  const setPhase = useCallback((id: string, next: DecisionPhase) => {
    if (mounted.current) setPhases((prev) => ({ ...prev, [id]: next }));
  }, []);

  const run = useCallback((sessionId: string, op: () => Promise<void>, onDone?: () => void) => {
    if (inflight.current.has(sessionId)) return;
    inflight.current.add(sessionId);
    attempts.current.set(sessionId, { op, onDone });
    setPhase(sessionId, { phase: "pending" });
    op().then(
      () => {
        setPhase(sessionId, { phase: "sent" });
        // The row normally leaves first; if it does not, the buttons must come back rather than stay off for good.
        setTimeout(() => {
          if (mounted.current) setPhases((prev) => (prev[sessionId]?.phase === "sent" ? { ...prev, [sessionId]: IDLE } : prev));
        }, SENT_REARM_MS);
        onDone?.();
      },
      (err: unknown) => {
        if (isAlreadyHandled(err)) {
          setPhase(sessionId, { phase: "handled", message: COPY.alreadyHandled });
          onDone?.();
        } else {
          setPhase(sessionId, { phase: "failed", message: COPY.couldNotSend });
        }
      },
    ).finally(() => inflight.current.delete(sessionId));
  }, [setPhase]);

  const retry = useCallback((sessionId: string) => {
    const attempt = attempts.current.get(sessionId);
    if (attempt) run(sessionId, attempt.op, attempt.onDone);
  }, [run]);

  const phaseFor = useCallback((sessionId: string): DecisionPhase => phases[sessionId] ?? IDLE, [phases]);

  return { run, retry, phaseFor };
}
