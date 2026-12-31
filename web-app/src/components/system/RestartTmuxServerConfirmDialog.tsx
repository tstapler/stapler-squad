"use client";

import { useRef } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { useAnalytics } from "@/lib/analytics";
import * as styles from "./RestartTmuxServerConfirmDialog.css";

interface RestartTmuxServerConfirmDialogProps {
  sessionCount: number;
  clientVersion: string;
  serverVersion: string;
  busy: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

/**
 * RestartTmuxServerConfirmDialog gates the destructive tmux-server-restart
 * action (used to resolve a client/server tmux version mismatch that
 * silently disables control mode) behind an explicit, informed confirmation:
 * every one of sessionCount live sessions loses its terminal (running
 * processes, scrollback) the instant this is confirmed.
 */
export function RestartTmuxServerConfirmDialog({
  sessionCount,
  clientVersion,
  serverVersion,
  busy,
  onConfirm,
  onCancel,
}: RestartTmuxServerConfirmDialogProps) {
  const confirmButtonRef = useRef<HTMLButtonElement>(null);
  const { track } = useAnalytics();

  return (
    <ModalFrame
      onClose={onCancel}
      role="alertdialog"
      dismissible={!busy}
      focus={{ initial: confirmButtonRef }}
      testIds={{ overlay: "restart-tmux-confirm-overlay" }}
    >
      <div className={styles.content}>
        <ModalHeading className={styles.heading}>Restart the tmux server?</ModalHeading>
        <p className={styles.body}>
          This server is running tmux <strong>{serverVersion}</strong>, but this app&apos;s tmux client is{" "}
          <strong>{clientVersion}</strong> — that mismatch disables control mode (terminal input/output falls back
          to slower, per-command calls) for as long as the server keeps running.
        </p>
        <p className={styles.body}>
          Restarting will immediately kill{" "}
          <strong>
            {sessionCount} live session{sessionCount === 1 ? "" : "s"}
          </strong>{" "}
          on this server — every running process and terminal scrollback is lost. Session work directories and git
          worktrees are untouched; sessions reconnect with a fresh terminal on next open. This cannot be undone.
        </p>
        <div className={styles.actions}>
          {// analytics-exempt
          <button
            type="button"
            className={styles.secondaryButton}
            onClick={() => {
              track({ name: "restart_tmux_server_cancelled", category: "user_action" });
              onCancel();
            }}
            disabled={busy}
            data-testid="restart-tmux-confirm-cancel"
          >
            Cancel
          </button>}
          {// analytics-exempt
          <button
            ref={confirmButtonRef}
            type="button"
            className={styles.dangerButton}
            onClick={() => {
              track({ name: "restart_tmux_server_confirmed", category: "user_action", labels: { session_count: String(sessionCount) } });
              onConfirm();
            }}
            disabled={busy}
            data-testid="restart-tmux-confirm-confirm"
          >
            {busy ? "Restarting…" : `Restart and kill ${sessionCount} session${sessionCount === 1 ? "" : "s"}`}
          </button>}
        </div>
      </div>
    </ModalFrame>
  );
}
