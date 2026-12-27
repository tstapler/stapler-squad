"use client";

import { useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import * as styles from "./PiDisableWarningDialog.css";

interface PiDisableWarningDialogProps {
  onAcknowledge: () => void;
  onCancel: () => void;
}

/**
 * PiDisableWarningDialog — mandatory acknowledgment gate for turning the
 * pi-support flag off (Epic 2.1, Story 2.1.2). Only shown when the
 * pi-extension-status check reports the global approval extension
 * (ssq-approval.ts) is actually installed — otherwise the flag toggles
 * immediately like any other flag, no dialog at all.
 *
 * A mandatory warning was chosen over auto-uninstalling the extension: see
 * project_plans/pi-support/implementation/plan.md's "Decision — mandatory
 * warning, not auto-uninstall" for Story 2.1.2.
 */
export function PiDisableWarningDialog({ onAcknowledge, onCancel }: PiDisableWarningDialogProps) {
  const acknowledgeButtonRef = useRef<HTMLButtonElement>(null);

  return (
    <ModalFrame
      onClose={onCancel}
      role="alertdialog"
      focus={{ initial: acknowledgeButtonRef }}
      testIds={{ overlay: "pi-disable-warning-overlay" }}
    >
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>pi approval extension stays installed</ModalHeading>
        <p className={styles.body} data-testid="pi-disable-warning-body">
          Disabling pi-support does NOT remove the pi approval extension (
          <code>ssq-approval.ts</code>) already installed at{" "}
          <code>~/.pi/agent/extensions/ssq-approval.ts</code>. Direct <code>pi</code> usage
          outside stapler-squad remains subject to it. Run{" "}
          <code>ssq-hooks install pi --uninstall</code> to remove it.
        </p>
        <div className={styles.actions}>
          {// analytics-exempt
          <button
            type="button"
            className={styles.secondaryButton}
            onClick={onCancel}
            data-testid="pi-disable-warning-cancel"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            ref={acknowledgeButtonRef}
            type="button"
            className={styles.primaryButton}
            onClick={onAcknowledge}
            data-testid="pi-disable-warning-acknowledge"
          >
            I understand
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
