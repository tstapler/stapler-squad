"use client";
// +feature: review-queue

import { visuallyHidden } from "@/styles/a11y.css";
import { useEffect } from "react";
import { skipNoticeText, type SkipNotice } from "./useSkipUndo";
import * as styles from "./QueueChrome.css";

interface QueueUndoSnackbarProps {
  notice: SkipNotice | null;
  canUndo: boolean;
  onUndo: () => void;
  onDismiss: () => void;
}

const isTyping = (t: EventTarget | null) =>
  t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName) || !!t.closest(".xterm"));

/** Bottom snackbar for skip and resolved-elsewhere notices; `z` or Ctrl+Z undoes while it is up. */
export function QueueUndoSnackbar({ notice, canUndo, onUndo, onDismiss }: QueueUndoSnackbarProps) {
  useEffect(() => {
    if (!canUndo) return;
    const onKey = (e: KeyboardEvent) => {
      if (isTyping(e.target) || e.isComposing || e.keyCode === 229) return;
      const plain = e.key === "z" && !e.ctrlKey && !e.metaKey && !e.altKey;
      const chord = e.key === "z" && (e.ctrlKey || e.metaKey) && !e.shiftKey;
      if (!plain && !chord) return;
      e.preventDefault();
      onUndo();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [canUndo, onUndo]);

  // The live region stays mounted so a screen reader announces text that arrives later; buttons sit outside it.
  return (
    <>
      <span className={visuallyHidden} role="status" aria-live="polite">{notice ? skipNoticeText(notice) : ""}</span>
      {notice ? (
    <div className={styles.snackbar} data-testid="queue-snackbar">
      <span aria-hidden="true">{skipNoticeText(notice)}</span>
      {canUndo ? (
        <button type="button" className={styles.touchButton} onClick={onUndo} data-testid="queue-undo" aria-keyshortcuts="z">{/* analytics-exempt */}
          Undo
        </button>
      ) : (
        <button type="button" className={styles.touchButton} onClick={onDismiss} aria-label="Dismiss message">{/* analytics-exempt */}
          OK
        </button>
      )}
    </div>
      ) : null}
    </>
  );
}
