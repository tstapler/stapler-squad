"use client";

import { useEffect, useRef, useState } from "react";
import type { FeatureFlag } from "@/gen/session/v1/session_pb";
import { resolveFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import {
  REVIEW_QUEUE_DENSE_LAYOUT_FLAG,
  REVIEW_QUEUE_PREFETCH_FLAG,
  loadFlags,
  peekFlags,
  subscribeFlags,
} from "./flagStore";
import { POOL_FLAG, terminalPoolActive } from "@/lib/transport/terminal-socket";

export type QueueDensityMode = "legacy" | "dense";

export interface ReviewQueueFlags {
  density: QueueDensityMode;
  /** How many next items to warm; 0 disables prefetch. */
  prefetchCap: 0 | 1 | 2;
}

/** The legacy path: what every reader gets when flags are unavailable. */
export const REVIEW_QUEUE_FLAGS_OFF: ReviewQueueFlags = { density: "legacy", prefetchCap: 0 };

/**
 * The one boundary parser for the review-queue flags. Prefetch is capped at one item when the terminal WebSocket
 * pool is off, so the rule lives only here. The warm renders nothing (ADR-042).
 */
export function resolveReviewQueueFlags(flags: FeatureFlag[] | null | undefined): ReviewQueueFlags {
  if (!flags) return REVIEW_QUEUE_FLAGS_OFF;
  const on = (name: string) => resolveFlagValue(flags, name) === true;
  const prefetchCap = on(REVIEW_QUEUE_PREFETCH_FLAG) ? (terminalPoolActive(on(POOL_FLAG)) ? 2 : 1) : 0;
  return { density: on(REVIEW_QUEUE_DENSE_LAYOUT_FLAG) ? "dense" : "legacy", prefetchCap };
}

/**
 * Review-queue flags for the page. Legacy until the flags load and when the read fails. The shared store re-reads
 * every 30 s, but a phone tab in the background has its timer throttled, so a flag flipped meanwhile only landed
 * after a manual reload: the hook also forces a re-read when the tab becomes visible, regains focus or comes back
 * online. The first render seeds from `peekFlags()` (null on a cold load), so the effect hydrates the value.
 *
 * `holdDensity` freezes the layout choice (not prefetch) while an item is open, so a flip never swaps the page
 * frame, and with it the selected terminal, under the operator; it applies once the detail closes.
 */
export function useReviewQueueFlags(holdDensity = false): ReviewQueueFlags {
  const [value, setValue] = useState<ReviewQueueFlags>(() => resolveReviewQueueFlags(peekFlags()));
  // The density to keep showing while `holdDensity` is set; null while not holding.
  const [frozen, setFrozen] = useState<ReviewQueueFlags["density"] | null>(null);
  const loadedOnce = useRef(peekFlags() !== null);

  useEffect(() => {
    let live = true;
    const apply = (flags: FeatureFlag[]) => {
      if (!live) return;
      const next = resolveReviewQueueFlags(flags);
      // The first real read is never held back: only a later flip waits for the detail to close.
      if (!loadedOnce.current) { loadedOnce.current = true; setFrozen(null); }
      setValue(next);
    };
    const read = (force = false) => void loadFlags(Date.now, force ? { force: true } : undefined).then(apply).catch(() => {});
    const unsubscribe = subscribeFlags(() => {
      const last = peekFlags();
      if (last) apply(last);
    });
    const onVisible = () => { if (document.visibilityState === "visible") read(true); };
    const onFocusOrOnline = () => read(true);
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("focus", onFocusOrOnline);
    window.addEventListener("online", onFocusOrOnline);
    read();
    return () => {
      live = false;
      unsubscribe();
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("focus", onFocusOrOnline);
      window.removeEventListener("online", onFocusOrOnline);
    };
  }, []);

  // Adjusting state during render (React's derived-state pattern) keeps this pure, unlike writing a ref.
  if (holdDensity && frozen === null) setFrozen(value.density);
  if (!holdDensity && frozen !== null) setFrozen(null);
  const shown = holdDensity && frozen !== null ? frozen : value.density;
  return shown === value.density ? value : { ...value, density: shown };
}
