"use client";

import { useMemo } from "react";

export type QueueStatus =
  | { kind: "offline"; text: string }
  | { kind: "stale"; text: string; action: "retry" }
  | { kind: "new"; text: string; action: "show" };

interface StatusInputs {
  online: boolean;
  /** Seconds since the last good fetch while a refresh is failing or the browser is offline; null when fresh. */
  staleSeconds: number | null;
  /** Items that arrived after the visible snapshot was frozen. */
  newCount: number;
}

function agoLabel(seconds: number): string {
  if (seconds < 60) return "under a minute ago";
  const minutes = Math.floor(seconds / 60);
  return minutes < 60 ? `${minutes}m ago` : `${Math.floor(minutes / 60)}h ago`;
}

/** Single strip status slot; priority offline > stale > "N new" so the strip never stacks banners. */
export function selectQueueStatus({ online, staleSeconds, newCount }: StatusInputs): QueueStatus | null {
  if (!online) {
    const age = staleSeconds !== null ? `. Showing data from ${agoLabel(staleSeconds)}` : "";
    return { kind: "offline", text: `Offline: actions need a connection${age}` };
  }
  if (staleSeconds !== null) return { kind: "stale", text: `Showing data from ${agoLabel(staleSeconds)}`, action: "retry" };
  if (newCount > 0) return { kind: "new", text: `${newCount} new, tap to show`, action: "show" };
  return null;
}

interface StatusSlotInputs {
  online: boolean;
  /** A refresh is failing and the rows on screen are the last good data. */
  refreshFailing: boolean;
  lastUpdatedAt: number | null;
  newCount: number;
}

/** Derives the stale age here (not in the header's render) so the clock read has one home. */
export function useQueueStatusSlot({ online, refreshFailing, lastUpdatedAt, newCount }: StatusSlotInputs): QueueStatus | null {
  const staleSeconds = (refreshFailing || !online) && lastUpdatedAt !== null ? Math.max(0, Math.floor((Date.now() - lastUpdatedAt) / 1000)) : null;
  return useMemo(() => selectQueueStatus({ online, staleSeconds, newCount }), [online, staleSeconds, newCount]);
}
