"use client";
// +feature: review-queue

import { useRef, type ReactNode, type RefObject } from "react";
import { useFocusTrap } from "@/lib/hooks/useFocusTrap";
import * as styles from "./QueueChrome.css";

interface QueueFilterSheetProps {
  open: boolean;
  activeCount: number;
  onClear: () => void;
  onClose: () => void;
  /** Receives focus back on close; the strip's filter button. */
  returnFocusRef: RefObject<HTMLElement | null>;
  /** The existing filter controls; the sheet owns only the chrome, not the filter state or URL keys. */
  children: ReactNode;
}

/** Bottom sheet shell: focus-trapped; Escape and Done close it and focus returns to the trigger. */
export function QueueFilterSheet({ open, activeCount, onClear, onClose, returnFocusRef, children }: QueueFilterSheetProps) {
  const sheetRef = useRef<HTMLDivElement>(null);
  useFocusTrap(sheetRef, open, returnFocusRef);

  if (!open) return null;
  return (
    <div
      className={styles.sheetBackdrop}
      onClick={onClose}
      onKeyDown={(e) => { if (e.key === "Escape") { e.stopPropagation(); onClose(); } }}
    >
      <div ref={sheetRef} className={styles.sheet} role="dialog" aria-modal="true" aria-label="Filter and sort" onClick={(e) => e.stopPropagation()} data-testid="queue-filter-sheet">
        <div className={styles.sheetHeader}>
          <h3 className={styles.stripTitle}>{activeCount > 0 ? `Filter (${activeCount})` : "Filter"}</h3>
          <span className={styles.spacer} />
          <button type="button" className={styles.touchButton} onClick={onClear} disabled={activeCount === 0}>{/* analytics-exempt */}Clear all</button>
          <button type="button" className={styles.touchButton} onClick={onClose}>{/* analytics-exempt */}Done</button>
        </div>
        {children}
      </div>
    </div>
  );
}

interface FilterShellProps {
  dense: boolean;
  open: boolean;
  activeCount: number;
  onClear: () => void;
  onClose: () => void;
  returnFocusRef: RefObject<HTMLElement | null>;
  /** The existing filter controls, already gated on `open`. */
  children: ReactNode;
}

/** Wraps the existing filter controls in the bottom sheet when dense; legacy renders them in place, unchanged. */
export function QueueFilterShell({ dense, open, activeCount, onClear, onClose, returnFocusRef, children }: FilterShellProps) {
  if (!dense) return <>{children}</>;
  return <QueueFilterSheet open={open} activeCount={activeCount} onClear={onClear} onClose={onClose} returnFocusRef={returnFocusRef}>{children}</QueueFilterSheet>;
}
