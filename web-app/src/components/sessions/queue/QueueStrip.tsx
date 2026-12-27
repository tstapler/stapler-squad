"use client";
// +feature: review-queue

import type { ReactNode, Ref } from "react";
import type { QueueStatus } from "./useQueueStatusSlot";
import * as styles from "./QueueChrome.css";

interface QueueStripProps {
  /** Needs-decision items: the headline "need you" count. */
  count: number;
  /** Informational (low-priority) items, shown beside it so a "0 need you" strip does not hide a long list. */
  infoCount?: number;
  /** Compact age of the oldest waiting item, e.g. "31m". */
  oldestLabel?: string;
  activeFilterCount: number;
  onOpenFilters: () => void;
  status: QueueStatus | null;
  onStatusAction?: (action: "retry" | "show") => void;
  filterOpen?: boolean;
  /** The filter sheet returns focus here on close. */
  filterRef?: Ref<HTMLButtonElement>;
  /** The panel's focus-restore target when the focused row disappears. */
  headingRef?: Ref<HTMLHeadingElement>;
  /** Overflow menu trigger and anything else the final layout adds. */
  children?: ReactNode;
}

/** One sticky 52 px strip: title, one count, oldest age, filter button; status text in a single slot below. */
export function QueueStrip({ count, infoCount = 0, oldestLabel, activeFilterCount, onOpenFilters, status, onStatusAction, filterOpen, filterRef, headingRef, children }: QueueStripProps) {
  return (
    <>
      <header className={`${styles.strip} ${styles.stripSticky}`} data-testid="queue-strip">
        <h2 className={styles.stripTitle} ref={headingRef} tabIndex={-1}>Review</h2>
        <span className={styles.stripMeta} data-testid="queue-strip-count">{`${count} need you`}</span>
        {infoCount > 0 && <span className={styles.stripMeta} data-testid="queue-strip-info">{`${infoCount} info`}</span>}
        {oldestLabel && <span className={styles.stripMeta}>{`oldest ${oldestLabel}`}</span>}
        <span className={styles.spacer} />
        <button type="button" ref={filterRef} aria-haspopup="dialog" aria-expanded={!!filterOpen} className={styles.touchButton} onClick={onOpenFilters} data-testid="queue-strip-filter">{/* analytics-exempt */}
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
