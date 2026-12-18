"use client";

import { visuallyHidden } from "@/styles/a11y.css";

/** Polite, atomic announcer for roving position and "Resolved elsewhere" messages. */
export function QueueLiveRegion({ message, version = 0 }: { message: string; version?: number }) {
  return (
    <div role="status" aria-live="polite" aria-atomic="true" className={visuallyHidden} data-testid="queue-live-region">
      <span key={version}>{message}</span>
    </div>
  );
}
