"use client";

import { useMemo } from "react";

export type QueueStatus =
  | { kind: "offline"; text: string }
  | { kind: "stale"; text: string; action: "retry" }
  | { kind: "new"; text: string; action: "show" };

interface StatusInputs {
  online: boolean;
  /** Seconds since the last good fetch while a refresh is failing; null when fresh. */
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
  if (!online) return { kind: "offline", text: "Offline: actions need a connection" };
  if (staleSeconds !== null) return { kind: "stale", text: `Showing data from ${agoLabel(staleSeconds)}`, action: "retry" };
  if (newCount > 0) return { kind: "new", text: `${newCount} new, tap to show`, action: "show" };
  return null;
}

export function useQueueStatusSlot(inputs: StatusInputs): QueueStatus | null {
  const { online, staleSeconds, newCount } = inputs;
  return useMemo(() => selectQueueStatus({ online, staleSeconds, newCount }), [online, staleSeconds, newCount]);
}
