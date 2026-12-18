"use client";

import { useEffect, useState } from "react";
import { useOnlineStatus } from "@/lib/hooks/useOnlineStatus";
import { selectWriteGate, type WriteGate } from "./queueFeedback";

const TICK_MS = 15_000;

/**
 * Whether approvals may be sent right now. `refreshFailing` is true while the queue's refresh errors and
 * the rows on screen are the last good data; a slow tick lets the 4 minute cutoff pass without a re-render trigger.
 */
export function useQueueWriteGate(refreshFailing: boolean, lastUpdatedAt: number | null, enabled = true): WriteGate {
  const online = useOnlineStatus();
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!enabled || !refreshFailing) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), TICK_MS);
    return () => clearInterval(t);
  }, [enabled, refreshFailing]);
  const staleSeconds = refreshFailing && lastUpdatedAt !== null ? Math.max(0, Math.floor((now - lastUpdatedAt) / 1000)) : null;
  return selectWriteGate({ online, staleSeconds });
}
