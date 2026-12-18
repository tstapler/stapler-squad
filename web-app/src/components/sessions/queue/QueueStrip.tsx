"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { QueueStatus } from "./useQueueStatusSlot";
import * as styles from "./QueueChrome.css";

interface QueueStripProps {
  count: number;
  /** Compact age of the oldest waiting item, e.g. "31m". */
  oldestLabel?: string;
  activeFilterCount: number;
  onOpenFilters: () => void;
  status: QueueStatus | null;
  onStatusAction?: (action: "retry" | "show") => void;
  /** Overflow menu trigger and anything else the final layout adds. */
  children?: ReactNode;
}

/** One sticky 52 px strip: title, one count, oldest age, filter button; status text in a single slot below. */
export function QueueStrip({ count, oldestLabel, activeFilterCount, onOpenFilters, status, onStatusAction, children }: QueueStripProps) {
  return (
    <>
      <header className={styles.strip} data-testid="queue-strip">
        <h2 className={styles.stripTitle}>Review</h2>
        <span className={styles.stripMeta} data-testid="queue-strip-count">{`${count} need you`}</span>
        {oldestLabel && <span className={styles.stripMeta}>{`oldest ${oldestLabel}`}</span>}
        <span className={styles.spacer} />
        <button type="button" className={styles.touchButton} onClick={onOpenFilters} data-testid="queue-strip-filter">{/* analytics-exempt */}
          {activeFilterCount > 0 ? `Filter (${activeFilterCount})` : "Filter"}
        </button>
        {children}
      </header>
      <div role="status" data-testid="queue-status-slot" data-kind={status?.kind}>
        {status && (
          <div className={styles.statusSlot}>
            <span>{status.text}</span>
            {"action" in status && (
              <button type="button" className={styles.touchButton} onClick={() => onStatusAction?.(status.action)}>{/* analytics-exempt */}
                {status.action === "retry" ? "Retry" : "Show"}
              </button>
            )}
          </div>
        )}
      </div>
    </>
  );
}
