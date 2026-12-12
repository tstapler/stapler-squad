"use client";

import * as styles from "./RemoteKindFields.css";

/**
 * Inline trust note for command-bearing remotes (info icon + "Note", no modal).
 * The wording is the short variant; the owner may swap it (plan Unresolved Questions).
 */
export function TrustNote() {
  return (
    <p className={styles.note} data-testid="trust-note">
      <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16" focusable="false">
        <circle cx="8" cy="8" r="7" fill="none" stroke="currentColor" strokeWidth="1.5" />
        <rect x="7.25" y="7" width="1.5" height="5" fill="currentColor" />
        <circle cx="8" cy="4.75" r="0.9" fill="currentColor" />
      </svg>
      <span>
        <span className={styles.noteLabel}>Note: </span>
        This command runs on this machine, as you, every time stapler-squad connects. Only enter a command you trust.
      </span>
    </p>
  );
}
