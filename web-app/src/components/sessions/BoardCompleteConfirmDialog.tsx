"use client";

import { useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./BoardCompleteConfirmDialog.css";

interface BoardCompleteConfirmDialogProps {
  sessionTitle: string;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * Gates a drop/move into the "Complete" board column (Task 3.1.0, AC12) — that move calls
 * StopByUser, which kills the session's tmux pane and can remove its worktree, and
 * legalBoardTransitions["complete"] = [] means there is no in-board drag-based undo.
 */
export function BoardCompleteConfirmDialog({ sessionTitle, onConfirm, onCancel }: BoardCompleteConfirmDialogProps) {
  const confirmButtonRef = useRef<HTMLButtonElement>(null);

  return (
    <ModalFrame
      onClose={onCancel}
      size="sm"
      role="alertdialog"
      focus={{ initial: confirmButtonRef }}
      testIds={{ panel: "board-complete-confirm-dialog", overlay: "board-complete-confirm-overlay" }}
    >
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>Stop &ldquo;{sessionTitle}&rdquo;?</ModalHeading>
        <p className={styles.body}>This ends its session.</p>
        <div className={styles.actions}>
          {// analytics-exempt
          <button
            type="button"
            className={styles.secondaryButton}
            onClick={onCancel}
            data-testid="board-complete-confirm-cancel"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            ref={confirmButtonRef}
            type="button"
            className={styles.dangerButton}
            onClick={onConfirm}
            data-testid="board-complete-confirm-confirm"
          >
            Confirm
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
