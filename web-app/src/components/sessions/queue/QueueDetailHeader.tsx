"use client";
// +feature: review-queue

import { forwardRef } from "react";
import * as styles from "./QueueDetailHeader.css";
import { itemPositionLabel } from "./queueCounting";

interface QueueDetailHeaderProps {
  title: string;
  /** 1-based position and total; hidden when the item is not in the visible queue. */
  position: number;
  total: number;
  onClose: () => void;
  onMore: () => void;
  /** The tab band is collapsed in queue detail; this reveals it. */
  tabsExpanded: boolean;
  onToggleTabs: () => void;
  /** Prev/Next live here only when no tray carries them (wide pane). */
  onPrevious?: () => void;
  onNext?: () => void;
}

/** Compact queue detail header (R3): one 56 px row, 44 px targets, secondary actions behind the overflow button. */
export const QueueDetailHeader = forwardRef<HTMLButtonElement, QueueDetailHeaderProps>(function QueueDetailHeader(
  { title, position, total, onClose, onMore, tabsExpanded, onToggleTabs, onPrevious, onNext }, moreRef,
) {
  return (
    <div className={styles.header} data-testid="session-header" data-kb-hide="">
      <button type="button" className={styles.iconButton} onClick={onClose} aria-label="Close and return to the queue">{/* analytics-exempt */}✕</button>
      <h2 className={styles.title} title={title} data-testid="session-header-title">{title}</h2>
      {position > 0 && total > 0 && <span className={styles.position} data-testid="queue-position">{itemPositionLabel(position, total)}</span>}
      {onPrevious && (
        <button type="button" className={styles.iconButton} onClick={onPrevious} aria-label="Previous item" data-testid="queue-header-prev">{/* analytics-exempt */}‹</button>
      )}
      {onNext && (
        <button type="button" className={styles.iconButton} onClick={onNext} aria-label="Next item" data-testid="queue-header-next">{/* analytics-exempt */}›</button>
      )}
      <button type="button" className={styles.textButton} onClick={onToggleTabs} aria-expanded={tabsExpanded} data-testid="queue-toggle-tabs">{/* analytics-exempt */}
        Details
      </button>
      <button ref={moreRef} type="button" className={styles.iconButton} onClick={onMore} aria-label="Session actions" data-testid="more-actions-button">{/* analytics-exempt */}⋯</button>
    </div>
  );
});
