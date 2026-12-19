"use client";

import { useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./BackwardSyncConfirmDialog.css";

interface BackwardSyncConfirmDialogProps {
  sourceDisplayName: string;
  itemCount: number;
  /** Up to 5 titles from the eligible set (see PreviewBackwardSyncImpact). */
  sampleTitles: string[];
  /**
   * True when the preview's underlying fetch hit its pagination cap — on
   * repos with an unusually large issue history, itemCount/sampleTitles are
   * a lower bound, not an exhaustive count. Surfaced as an explicit caveat
   * rather than implying full coverage.
   */
  possiblyIncomplete: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * BackwardSyncConfirmDialog — gates the first enable of backward sync
 * (Epic 4.4, Story 4.4.2) with a preview of how many already-imported items
 * would immediately archive, and informed-consent copy stating the archive
 * isn't undone by re-disabling the toggle. Only flips the toggle on Confirm.
 */
export function BackwardSyncConfirmDialog({
  sourceDisplayName,
  itemCount,
  sampleTitles,
  possiblyIncomplete,
  onConfirm,
  onCancel,
}: BackwardSyncConfirmDialogProps) {
  const confirmButtonRef = useRef<HTMLButtonElement>(null);

  const shown = sampleTitles.slice(0, 5);
  const remaining = itemCount - shown.length;
  const titlesText = shown.length > 0 ? `${shown.join(", ")}${remaining > 0 ? `, and ${remaining} more` : ""}` : "";

  return (
    <ModalFrame
      onClose={onCancel}
      role="alertdialog"
      focus={{ initial: confirmButtonRef }}
      testIds={{ overlay: "backward-sync-confirm-overlay" }}
    >
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>Reflect GitHub status back for {sourceDisplayName}?</ModalHeading>
        <p className={styles.body}>
          Enabling this will immediately archive {itemCount} already-imported item{itemCount === 1 ? "" : "s"} whose
          linked GitHub issue is closed and can&apos;t be undone by disabling this toggle again
          {titlesText ? `: ${titlesText}` : ""}. Continue?
        </p>
        {possiblyIncomplete && (
          <p className={styles.body} data-testid="backward-sync-confirm-incomplete-caveat">
            This repository has a large issue history — the count above may be incomplete. More
            already-closed items than shown could be archived once enabled.
          </p>
        )}
        <div className={styles.actions}>
          {// analytics-exempt
          <button
            type="button"
            className={styles.secondaryButton}
            onClick={onCancel}
            data-testid="backward-sync-confirm-cancel"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            ref={confirmButtonRef}
            type="button"
            className={styles.primaryButton}
            onClick={onConfirm}
            data-testid="backward-sync-confirm-confirm"
          >
            Confirm
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
