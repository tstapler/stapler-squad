"use client";

import { useMemo, useRef, type ReactNode } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { Skeleton } from "@/components/ui/Skeleton";
import { footer, title } from "@/components/ui/Modal.css";
import * as pageStyles from "@/app/backlog/flow/flow.css";
import * as styles from "./flow.css";

const SKELETON_ROWS = 4;

interface FlowDialogProps {
  title: string;
  testId: string;
  onClose: () => void;
  /** Where focus goes on close: the button that opened the dialog. */
  returnFocusTo: HTMLElement | null;
  busy?: boolean;
  children: ReactNode;
}

/**
 * Modal shell shared by the drill-down drawer and the item timeline: focus lands on the heading,
 * Tab stays inside (Radix), Escape, X and Close all call `onClose`, focus returns to the invoker.
 */
export function FlowDialog({ title: heading, testId, onClose, returnFocusTo, busy = false, children }: FlowDialogProps) {
  const headingRef = useRef<HTMLHeadingElement>(null);
  const restoreRef = useMemo(() => ({ current: returnFocusTo }), [returnFocusTo]);
  return (
    <ModalFrame
      onClose={onClose}
      size="lg"
      focus={{ initial: headingRef, restore: restoreRef }}
      testIds={{ panel: testId }}
    >
      <div className={styles.dialogBody} aria-busy={busy || undefined} data-testid={`${testId}-body`}>
        <ModalHeading ref={headingRef} tabIndex={-1} className={`${title} ${styles.dialogTitle}`}>
          {heading}
        </ModalHeading>
        <button type="button" className={styles.dialogClose} aria-label="Close dialog" onClick={onClose}>{/* analytics-exempt */}
          ×
        </button>
        {children}
        <div className={footer}>
          <button type="button" className={styles.textButton} onClick={onClose}>{/* analytics-exempt */}
            Close
          </button>
        </div>
      </div>
    </ModalFrame>
  );
}

export function DialogSkeleton() {
  return (
    <div className={pageStyles.skeletonRows} aria-busy="true" data-testid="flow-dialog-skeleton">
      {Array.from({ length: SKELETON_ROWS }, (_, i) => (
        <Skeleton key={i} height={20} />
      ))}
    </div>
  );
}

export function DialogError({ message, onRetry }: { message: string; onRetry: () => void }) {
  return (
    <div className={pageStyles.stateBlock} role="alert">
      <p>
        {message} <button type="button" className={styles.textButton} onClick={onRetry}>{/* analytics-exempt */}Retry</button>
      </p>
    </div>
  );
}
