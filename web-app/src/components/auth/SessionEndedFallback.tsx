"use client";

import { loginUrl } from "@/lib/config";
import * as styles from "./SessionExpiredOverlay.css";

/** Non-lazy last resort when the expiry dialog's chunk cannot load: the page stays as it is, one link leaves it. */
export function SessionEndedFallback() {
  const { pathname, search, hash } = window.location;
  return (
    <div className={styles.bar} role="status" data-testid="session-ended-fallback">
      <span>Session ended.</span>
      <a className={styles.barButton} href={loginUrl("expired", `${pathname}${search}${hash}`)}>
        {/* analytics-exempt */}
        Sign in
      </a>
    </div>
  );
}
