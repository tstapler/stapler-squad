import { useRef, type RefObject } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./page.css";

interface DeleteSessionConfirmModalProps {
  target: Session;
  /** Element that gets focus when the dialog closes (the session row that was selected). */
  returnFocusRef: RefObject<HTMLElement | null>;
  onCancel: () => void;
  onConfirm: (sessionId: string) => Promise<void>;
}

/**
 * Delete confirmation modal (triggered by the 'd' keyboard shortcut).
 *
 * All three buttons below are analytics-exempt: Close/Cancel only dismiss
 * the modal, and Delete's track("session_deleted") call lives one level up in
 * the onConfirm callback's own handleDeleteSession (page.tsx) — the
 * analytics/require-on-click lint rule can't see across that prop boundary.
 */
export function DeleteSessionConfirmModal({
  target,
  returnFocusRef,
  onCancel,
  onConfirm,
}: DeleteSessionConfirmModalProps) {
  const cancelRef = useRef<HTMLButtonElement>(null);
  return (
    <ModalFrame onClose={onCancel} role="alertdialog" focus={{ initial: cancelRef, restore: returnFocusRef }}>
      <div className={styles.modalHeader}>
        <ModalHeading>Delete Session</ModalHeading>
        {// analytics-exempt
        <button className={styles.closeButton} onClick={onCancel} aria-label="Close">
          ✕
        </button>}
      </div>
      <div className={styles.modalBody}>
        <p>Delete &quot;{target.title}&quot;?</p>
        <p style={{ color: "var(--error, #ef4444)", fontSize: "0.875rem", marginTop: "0.5rem" }}>
          This action cannot be undone.
        </p>
        <div className={styles.deleteConfirmActions}>
          {// analytics-exempt
          <button ref={cancelRef} className={styles.cancelButton} onClick={onCancel}>
            Cancel
          </button>}
          {// analytics-exempt
          <button
            className={styles.dangerButton}
            onClick={async () => {
              onCancel();
              await onConfirm(target.id);
            }}
          >
            Delete
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
