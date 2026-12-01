"use client";

import { AlertTriangle } from "lucide-react";
import * as styles from "./SessionExpiredOverlay.css";

/** Collapsed form of the expired overlay: the page stays readable and selectable, one button brings the dialog back. */
export function SessionExpiredBar({ onReopen }: { onReopen: () => void }) {
  return (
    <div className={styles.bar} role="status" data-testid="session-expired-bar">
      <AlertTriangle size={18} aria-hidden="true" />
      <span>Session ended.</span>
      <button type="button" className={styles.barButton} onClick={onReopen}>
        {/* analytics-exempt */}
        Sign in again
      </button>
    </div>
  );
}
