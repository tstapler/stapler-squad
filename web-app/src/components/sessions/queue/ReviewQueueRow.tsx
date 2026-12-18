"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { visuallyHidden } from "@/styles/a11y.css";
import { selectRowFields } from "./reviewRowFields";
import type { RovingRowProps } from "./useRovingRows";
import * as styles from "./ReviewQueueRow.css";

interface ReviewQueueRowProps {
  item: ReviewItem;
  /** Injected for tests; defaults to the wall clock. */
  nowMs?: number;
  current: boolean;
  onOpen: () => void;
  roving: RovingRowProps;
  /** Rule name while the row is shown disabled after auto-resolution. */
  autoResolvedRule?: string;
  /** The legacy focus tracker (`useFocusRestoreOnRemoval`'s ref), so focus restore after removal keeps working. */
  focusedIdRef?: { current: string | null };
  /** Rendered beside, never inside, the row button (no nested interactive content); current row only. */
  actions?: ReactNode;
}

/**
 * Dense queue row (R2 provisional E). The whole row is one button; the `data-testid` contract of the legacy
 * row (`current-item`/`review-item` wrapper, `review-item-<id>` target) is kept.
 */
export function ReviewQueueRow({
  item, nowMs = Date.now(), current, onOpen, roving, autoResolvedRule, focusedIdRef, actions,
}: ReviewQueueRowProps) {
  const f = selectRowFields(item, nowMs);
  return (
    <div
      role="listitem"
      className={styles.listItem}
      data-testid={current ? "current-item" : "review-item"}
      data-session-id={f.sessionId}
      data-auto-resolved={autoResolvedRule ? "true" : undefined}
      onFocus={() => { if (focusedIdRef) focusedIdRef.current = f.sessionId; }}
      onBlur={() => { if (focusedIdRef?.current === f.sessionId) focusedIdRef.current = null; }}
    >
      <button
        type="button"
        className={styles.row({ current, dimmed: !!autoResolvedRule })}
        data-testid={`review-item-${f.sessionId}`}
        data-current={current ? "true" : undefined}
        data-kind={f.kind}
        aria-current={current ? "true" : undefined}
        aria-disabled={autoResolvedRule ? "true" : undefined}
        onClick={autoResolvedRule ? undefined : onOpen}
        {...roving}
      >
        <span className={styles.age}>
          <span aria-hidden="true">{f.ageLabel}</span>
          <span className={visuallyHidden}>{`Waiting ${f.ageLabel}`}</span>
        </span>
        <span className={styles.title}>{f.title}</span>
        <span className={styles.severity} data-testid={`row-severity-${f.sessionId}`}>
          {f.severity ? f.severity.label : ""}
        </span>
        <span className={styles.ask}>
          <span className={styles.kindChip}>{f.kindLabel}</span>
          {autoResolvedRule ? `Auto-resolved by rule: ${autoResolvedRule}` : f.ask.text}
          {f.diff && (
            <span className={styles.diffChip}>{`+${f.diff.added} -${f.diff.removed}`}</span>
          )}
        </span>
      </button>
      {current && actions ? <div className={styles.actions}>{actions}</div> : null}
    </div>
  );
}
