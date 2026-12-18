"use client";

import { useEffect, useMemo, useRef, useState } from "react";
import { selectToReady } from "@/lib/telemetry/selectToReady";
import { lastHandshakeSizeHint } from "@/lib/terminal/handshakeDims";
import { warmReviewQueueRuntime } from "@/lib/terminal/runtimeWarmup";
import { StreamWarmer, type OpenWarmStream } from "@/lib/terminal/StreamWarmer";
import { computeWarmSet, readWarmEnvironment, type WarmCap } from "@/lib/terminal/warmPolicy";

// Loaded on first warm: keeps the transport out of the flag-off path and out of page unit tests.
const openLazily: OpenWarmStream = (id, size, signal) =>
  import("@/lib/terminal/openPrewarmStream").then((m) => m.openPrewarmStream(id, size, signal));

export interface ReviewQueuePrefetchInput {
  /** Queue order. */
  sessionIds: readonly string[];
  /** The open item, or null while none is open. */
  selectedId: string | null;
  /** 0 disables everything (flag off); see resolveReviewQueueFlags. */
  cap: WarmCap;
}

/**
 * Warms the hubs of the open item's neighbours (next `cap`, previous 1), and the queue head while nothing is open, so
 * stepping to them skips the server's first-attach resize wait (ADR-042). Warming starts only once the open item's
 * first paint has completed, and any selection change cancels what is in flight.
 */
export function useReviewQueuePrefetch({ sessionIds, selectedId, cap }: ReviewQueuePrefetchInput): void {
  const warmerRef = useRef<StreamWarmer | null>(null);
  const [readyId, setReadyId] = useState<string | null>(null);
  const [prevSelectedId, setPrevSelectedId] = useState(selectedId);
  // A selection change invalidates the previous paint signal (revisiting A must wait for A's new paint).
  if (prevSelectedId !== selectedId) {
    setPrevSelectedId(selectedId);
    setReadyId(null);
  }
  const enabled = cap > 0;

  useEffect(() => {
    if (!enabled) return;
    warmReviewQueueRuntime();
    const warmer = new StreamWarmer({
      open: openLazily,
      environment: readWarmEnvironment,
    });
    warmerRef.current = warmer;
    const off = selectToReady.onReady((id) => {
      const size = lastHandshakeSizeHint();
      if (size) warmer.noteAttached(id, size);
      setReadyId(id);
    });
    return () => {
      off();
      warmer.cancelAll();
      warmerRef.current = null;
    };
  }, [enabled]);

  // Stable while the ordered ids are unchanged, so the effect below can depend on it without a lint override.
  const idsKey = sessionIds.join("\n");
  const orderedIds = useMemo(() => (idsKey === "" ? [] : idsKey.split("\n")), [idsKey]);
  useEffect(() => {
    const warmer = warmerRef.current;
    if (!warmer) return;
    const settled = selectedId === null || readyId === selectedId;
    if (!settled) {
      warmer.cancelAll();
      return;
    }
    warmer.setTargets(computeWarmSet(orderedIds, selectedId, cap), lastHandshakeSizeHint());
  }, [cap, selectedId, readyId, orderedIds]);
}
