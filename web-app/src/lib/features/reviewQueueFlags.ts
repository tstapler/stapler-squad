"use client";

import { useEffect, useState } from "react";
import type { FeatureFlag } from "@/gen/session/v1/session_pb";
import { resolveFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import {
  REVIEW_QUEUE_DENSE_LAYOUT_FLAG,
  REVIEW_QUEUE_PREFETCH_FLAG,
  REVIEW_QUEUE_SNAPSHOT_FIRST_FLAG,
  loadFlags,
  peekFlags,
  subscribeFlags,
} from "./flagStore";
import { POOL_FLAG, terminalPoolActive } from "@/lib/transport/terminal-socket";

export type QueueDensityMode = "legacy" | "dense";

export interface ReviewQueueFlags {
  density: QueueDensityMode;
  snapshotFirst: boolean;
  /** How many next items to warm; 0 disables prefetch. */
  prefetchCap: 0 | 1 | 2;
}

/** The legacy path: what every reader gets when flags are unavailable. */
export const REVIEW_QUEUE_FLAGS_OFF: ReviewQueueFlags = { density: "legacy", snapshotFirst: false, prefetchCap: 0 };

/**
 * The one boundary parser for the review-queue flags. Prefetch needs snapshot-first (it warms with a snapshot
 * frame) and is capped at one item when the terminal WebSocket pool is off, so the rule lives only here.
 */
export function resolveReviewQueueFlags(flags: FeatureFlag[] | null | undefined): ReviewQueueFlags {
  if (!flags) return REVIEW_QUEUE_FLAGS_OFF;
  const on = (name: string) => resolveFlagValue(flags, name) === true;
  const snapshotFirst = on(REVIEW_QUEUE_SNAPSHOT_FIRST_FLAG);
  const prefetchCap = snapshotFirst && on(REVIEW_QUEUE_PREFETCH_FLAG) ? (terminalPoolActive(on(POOL_FLAG)) ? 2 : 1) : 0;
  return { density: on(REVIEW_QUEUE_DENSE_LAYOUT_FLAG) ? "dense" : "legacy", snapshotFirst, prefetchCap };
}

/**
 * Review-queue flags for the page. Legacy until the flags load and when the read fails; re-reads with the
 * shared store, but the flags are documented as applying on the next page load. The first render seeds from
 * `peekFlags()`, which is null on a cold load, so the effect below is what hydrates the value (one extra render).
 */
export function useReviewQueueFlags(): ReviewQueueFlags {
  const [value, setValue] = useState<ReviewQueueFlags>(() => resolveReviewQueueFlags(peekFlags()));

  useEffect(() => {
    let live = true;
    const apply = (flags: FeatureFlag[]) => { if (live) setValue(resolveReviewQueueFlags(flags)); };
    const read = () => void loadFlags(Date.now).then(apply).catch(() => {});
    const unsubscribe = subscribeFlags(() => {
      const last = peekFlags();
      if (last) apply(last);
    });
    read();
    return () => {
      live = false;
      unsubscribe();
    };
  }, []);

  return value;
}
