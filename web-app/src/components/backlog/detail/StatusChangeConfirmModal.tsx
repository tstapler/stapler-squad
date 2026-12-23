"use client";
// +feature: backlog:workflow-suggestions

import { useRef, useState } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { ModalFrame, ModalHeading, ModalBlurb } from "@/components/ui/ModalFrame";
import * as styles from "./DiagnoseSessionPanel.css";

export interface StatusChangeConfirmModalProps {
  itemTitle: string;
  targetStatus: string;
  /** The diagnose agent's verbatim recommendation. */
  recommendation: string;
  /** Runs the RPC; a rejection keeps the modal open and shows the error. */
  onConfirm: () => Promise<void>;
  onCancel: () => void;
}

const STALE_MESSAGE = "The item's status has already changed — it may have been updated by another action. Refresh to see the current state.";

function statusLabel(status: string): string {
  return status.replace(/_/g, " ");
}

function isStaleError(err: unknown): boolean {
  if (ConnectError.from(err).code === Code.FailedPrecondition) return true;
  const message = err instanceof Error ? err.message : String(err);
  return /precondition|expected_status|expected_updated_at|stale|status has changed/i.test(message);
}

/** Confirm/cancel prompt for applying a diagnose agent's proposed status change. */
export function StatusChangeConfirmModal({ itemTitle, targetStatus, recommendation, onConfirm, onCancel }: StatusChangeConfirmModalProps) {
  const cancelRef = useRef<HTMLButtonElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const archive = targetStatus === "archived";
  const heading = archive ? `Archive "${itemTitle}"?` : `Move "${itemTitle}" to ${statusLabel(targetStatus)}?`;
  const confirmLabel = archive ? "Archive" : targetStatus === "done" ? "Mark as Done" : `Mark as ${statusLabel(targetStatus)}`;

  const handleConfirm = async () => {
    setBusy(true);
    setError(null);
    try {
      await onConfirm();
    } catch (err) {
      setError(isStaleError(err) ? STALE_MESSAGE : err instanceof Error && err.message ? err.message : "Could not apply the status change.");
    } finally {
      setBusy(false);
    }
  };

  return (
    <ModalFrame onClose={onCancel} role="alertdialog" described dismissible={!busy} focus={{ initial: cancelRef }} testIds={{ panel: "status-change-confirm-modal" }}>
      <div className={styles.confirmBody}>
        <ModalHeading>{heading}</ModalHeading>
        <ModalBlurb>{recommendation}</ModalBlurb>
        <div data-testid="status-change-target">Proposed status: {statusLabel(targetStatus)}</div>
        {error && (
          <div role="alert" className={styles.confirmError}>
            {error}
          </div>
        )}
        <div className={styles.confirmActions}>
          <button ref={cancelRef} type="button" className={styles.dismissButton} onClick={onCancel} disabled={busy}>
            {/* analytics-exempt */}
            Cancel
          </button>
          <button type="button" className={archive ? styles.confirmDanger : styles.applyButton} onClick={() => void handleConfirm()} disabled={busy}>
            {/* analytics-exempt */}
            {confirmLabel}
          </button>
        </div>
      </div>
    </ModalFrame>
  );
}
