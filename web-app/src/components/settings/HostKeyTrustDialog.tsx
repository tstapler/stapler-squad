"use client";

import { useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import * as styles from "./HostKeyTrustDialog.css";

export interface HostKeyTrustDialogProps {
  /** "host" or "host:port" as shown to the user (ux.md Surface 3). */
  host: string;
  port: number;
  /** False for a remote with no network port (kind stdio), which shows only the workspace name. */
  showPort?: boolean;
  fingerprint: string;
  onTrust: () => void;
  onCancel: () => void;
}

/**
 * HostKeyTrustDialog — the TOFU (trust-on-first-use) confirmation modal
 * shown when TestRemoteConnection reports host_key_unknown=true (Task
 * 6.1.1c). Per ux.md Surface 3 / research/ux.md §1's VS Code precedent this
 * is a MODAL, not an inline prompt or a silent auto-trust: the remote is not
 * persisted until "Trust and connect" is explicitly clicked, and focus
 * starts on Cancel (not Trust) so a stray Enter keypress can't silently
 * trust an unverified host.
 */
export function HostKeyTrustDialog({ host, port, showPort = true, fingerprint, onTrust, onCancel }: HostKeyTrustDialogProps) {
  const cancelButtonRef = useRef<HTMLButtonElement>(null);
  // Bottom sheet on phones (ux.md Surface 3's mobile mock), centered dialog elsewhere.
  const isPhone = useMediaQuery("(max-width: 600px)");

  // Default focus lands on Cancel, not "Trust and connect" -- ux.md
  // Surface 3 interaction flow step 1. Backdrop click == Cancel, never Trust (AC7).
  return (
    <ModalFrame
      onClose={onCancel}
      variant={isPhone ? "sheet" : "dialog"}
      role="alertdialog"
      focus={{ initial: cancelButtonRef }}
      testIds={{ overlay: "host-key-trust-overlay" }}
    >
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>Verify host identity</ModalHeading>
        <p className={styles.body}>
          Stapler Squad has not connected to this host before. Verify the fingerprint matches what the
          remote&apos;s administrator (you) expects.
        </p>

        <dl className={styles.detailList}>
          <dt className={styles.detailTerm}>Host</dt>
          <dd className={styles.detailValue} data-testid="host-key-trust-host">
            {showPort ? `${host}:${port || 22}` : host}
          </dd>
          <dt className={styles.detailTerm}>Key type</dt>
          <dd className={styles.detailValue}>ED25519</dd>
          <dt className={styles.detailTerm}>Fingerprint</dt>
          <dd className={[styles.detailValue, styles.fingerprint].join(" ")} data-testid="host-key-trust-fingerprint">
            {fingerprint}
          </dd>
        </dl>

        <div className={styles.actions}>
          {// analytics-exempt
          <button
            ref={cancelButtonRef}
            type="button"
            className={styles.secondaryButton}
            onClick={onCancel}
            data-testid="host-key-trust-cancel"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            type="button"
            className={styles.primaryButton}
            onClick={onTrust}
            data-testid="host-key-trust-confirm"
          >
            Trust and connect
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
