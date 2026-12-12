"use client";

import type { RemoteConfigInfo } from "@/lib/hooks/useRemotesService";
import type { RowStatus } from "@/components/settings/remoteRowStatus";
import * as styles from "./RemotesPage.css";

export const KIND_LABELS: Record<string, string> = { stdio: "SSH via command" };

export const isCommandRemote = (r: RemoteConfigInfo) => r.kind !== "" && r.kind !== "ssh";

export interface RemoteRowProps {
  remote: RemoteConfigInfo;
  /** `ssh_command_remotes` is on. */
  flagOn: boolean;
  authEnabled: boolean;
  /** The caller may edit and trust command-bearing remotes from this UI. */
  canManageCommand: boolean;
  /** Plain status text for a direct remote. */
  testStatus?: string;
  /** Structured status for a command-bearing remote. */
  rowStatus?: RowStatus;
  testing: boolean;
  confirmingDelete: boolean;
  deleting: boolean;
  onTest: () => void;
  onEdit: () => void;
  onTrust: () => void;
  onAskDelete: () => void;
  onConfirmDelete: () => void;
  onCancelDelete: () => void;
}

function statusText(status: RowStatus | undefined): string {
  switch (status?.state) {
    case "connected":
      return "Connected";
    case "needs-trust":
      return status.justSaved ? "Saved, not yet trusted" : "Needs trust";
    case "failed":
      return status.message;
    default:
      return "Saved, not yet verified";
  }
}

function hiddenCommandText(authEnabled: boolean): string {
  return authEnabled
    ? "Command hidden. Sign in to view it."
    : "Command hidden. Turn on authentication (`require_local_auth`) or use the `:8444` listener to view it.";
}

/** One Remotes list row. Command-bearing kinds add a badge and the disabled, redacted and needs-trust states. */
export function RemoteRow(props: RemoteRowProps) {
  const { remote: r, flagOn, authEnabled, canManageCommand, testStatus, rowStatus, testing } = props;
  const command = isCommandRemote(r);
  const disabled = command && !flagOn;
  const redacted = command && r.commandRedacted;
  const usable = !disabled && !redacted;
  const needsTrust = command && usable && rowStatus?.state === "needs-trust";
  // The list RPC carries no status, so command remotes read "Saved, not yet verified" again after a reload.
  const status = command ? (usable ? statusText(rowStatus) : "") : (testStatus ?? "");

  return (
    <div className={styles.listItem} data-testid={`remote-row-${r.name}`}>
      <div className={styles.listItemInfo}>
        <div className={styles.listItemNameRow}>
          <span className={styles.listItemName}>{r.name}</span>
          {command && (
            <span className={styles.kindBadge} data-testid={`remote-kind-${r.name}`}>
              {KIND_LABELS[r.kind] ?? r.kind}
            </span>
          )}
          <span className={styles.listItemMeta}>
            {command ? r.target : `${r.user}@${r.host}${r.port ? `:${r.port}` : ""}`}
          </span>
        </div>
        <span className={styles.listItemMeta}>{r.basePath}</span>
        {disabled && (
          <span className={styles.listItemStatus} data-testid={`remote-disabled-${r.name}`}>
            Disabled. Command remotes are turned off; set ssh_command_remotes in config.json to use this remote.
          </span>
        )}
        {redacted && !disabled && (
          <span className={styles.listItemStatus} data-testid={`remote-redacted-${r.name}`}>
            {hiddenCommandText(authEnabled)}
          </span>
        )}
        {status && (
          <span className={styles.listItemStatus} role="status" aria-live="polite" data-testid={`remote-status-${r.name}`}>
            {status}
          </span>
        )}
        {needsTrust && !canManageCommand && (
          <span className={styles.listItemMeta} data-testid={`remote-trust-hint-${r.name}`}>
            Run <code>stapler-squad remote trust {r.name}</code> to trust it.
          </span>
        )}
      </div>
      <div className={styles.actionRow}>
        {props.confirmingDelete ? (
          <>
            <span className={styles.confirmText}>Remove {r.name}?</span>
            <button
              className={styles.confirmDeleteBtn}
              onClick={props.onConfirmDelete}
              disabled={props.deleting}
              data-testid={`remote-confirm-delete-${r.name}`}
            >{/* analytics-exempt */}
              {props.deleting ? "Removing…" : "Remove"}
            </button>
            <button className={styles.smallBtn} onClick={props.onCancelDelete} disabled={props.deleting} data-testid={`remote-cancel-delete-${r.name}`}>{/* analytics-exempt */}
              Cancel
            </button>
          </>
        ) : (
          <>
            {needsTrust && canManageCommand && (
              <button
                className={styles.smallBtn}
                onClick={props.onTrust}
                disabled={!(rowStatus?.state === "needs-trust" && rowStatus.fingerprint)}
                data-testid={`remote-trust-${r.name}`}
              >{/* analytics-exempt */}
                Trust
              </button>
            )}
            {usable && command && canManageCommand && (
              <button className={styles.smallBtn} onClick={props.onEdit} data-testid={`remote-edit-${r.name}`}>{/* analytics-exempt */}
                Edit
              </button>
            )}
            {usable && (
              <button className={styles.smallBtn} onClick={props.onTest} disabled={testing} data-testid={`remote-test-${r.name}`}>{/* analytics-exempt */}
                {testing ? "Testing…" : "Test"}
              </button>
            )}
            <button className={styles.deleteBtn} onClick={props.onAskDelete} aria-label={`Delete ${r.name}`} data-testid={`remote-delete-${r.name}`}>{/* analytics-exempt */}
              Delete
            </button>
          </>
        )}
      </div>
    </div>
  );
}
