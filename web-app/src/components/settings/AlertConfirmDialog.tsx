"use client";

import { useRef, type ReactNode, type RefObject } from "react";
import { ModalBlurb, ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./AlertConfirmDialog.css";

export interface AlertConfirmDialogProps {
  heading: string;
  /** Body slot; the dialog's accessible description. */
  children: ReactNode;
  confirmLabel: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  /** Confirm stays focusable (aria-disabled) but does nothing until this is false. */
  confirmDisabled?: boolean;
  /** Id of a visible hint explaining why confirm is disabled. */
  confirmDescribedById?: string;
  /**
   * Element that gets focus after close. Safari and Firefox on macOS do not
   * focus a button on click, so the hook's "previously focused" can be body.
   */
  returnFocusRef?: RefObject<HTMLElement | null>;
  /** Lets the body move focus to Cancel without a global DOM query. */
  cancelButtonRef?: RefObject<HTMLButtonElement | null>;
}

/**
 * Confirmation for dangerous actions: role="alertdialog", initial focus on
 * Cancel (never the primary action), backdrop click and Escape cancel. Focus
 * trap, restore, scroll lock and placement come from ModalFrame.
 * PiDisableWarningDialog is not reused: it focuses its primary button.
 */
export function AlertConfirmDialog({
  heading,
  children,
  confirmLabel,
  cancelLabel = "Cancel",
  onConfirm,
  onCancel,
  confirmDisabled = false,
  confirmDescribedById,
  returnFocusRef,
  cancelButtonRef,
}: AlertConfirmDialogProps) {
  const ownCancelRef = useRef<HTMLButtonElement>(null);
  const cancelRef = cancelButtonRef ?? ownCancelRef;

  return (
    <ModalFrame
      onClose={onCancel}
      role="alertdialog"
      described
      focus={{ initial: cancelRef, restore: returnFocusRef }}
      testIds={{ panel: "alert-confirm-dialog", overlay: "alert-confirm-overlay" }}
    >
      <div className={styles.dialog}>
        <ModalHeading className={styles.heading}>{heading}</ModalHeading>
        <ModalBlurb asChild>
          <div className={styles.body}>{children}</div>
        </ModalBlurb>
        <div className={styles.actions}>
          {// analytics-exempt
          <button
            ref={cancelRef}
            type="button"
            className={styles.cancelButton}
            onClick={onCancel}
            data-testid="alert-confirm-cancel"
          >
            {cancelLabel}
          </button>}
          {// analytics-exempt
          <button
            type="button"
            className={styles.confirmButton}
            aria-disabled={confirmDisabled || undefined}
            aria-describedby={confirmDisabled ? confirmDescribedById : undefined}
            onClick={() => {
              if (!confirmDisabled) onConfirm();
            }}
            data-testid="alert-confirm-confirm"
          >
            {confirmLabel}
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
