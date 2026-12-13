"use client";

import { useEffect, useRef, useState } from "react";
import type { ReactNode } from "react";
import { AlertCircle } from "lucide-react";
import type { AuthStatusErrorKind } from "@/lib/auth/passkey";
import { reloadAfterReauth } from "@/lib/auth/authEvents";
import { actionButton, quietButton, stack } from "@/components/auth/authSurface.css";
import * as styles from "./login.css";

const SLOW_STATUS_MS = 8000;

/** The centered card every login state shares. */
export function LoginFrame({ children, wide = false }: { children: ReactNode; wide?: boolean }) {
  return (
    <main id="main-content" className={styles.container}>
      <div className={wide ? styles.cardWide : styles.card}>{children}</div>
    </main>
  );
}

/** Status text while the first auth check is pending; says so after 8 s but never navigates. */
export function CheckingStatus() {
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setSlow(true), SLOW_STATUS_MS);
    return () => clearTimeout(timer);
  }, []);
  return (
    <p className={styles.hint} role="status">
      {slow ? "Still checking. The server is slow to respond." : "Checking auth status..."}
    </p>
  );
}

interface ServerErrorPanelProps {
  errorKind?: AuthStatusErrorKind;
  /** Re-fetches status; the panel disappears when that succeeds. */
  onRetry: () => Promise<unknown>;
}

/** A failed status fetch: never a sign-in view, because the sign-in mode is unknown. */
export function ServerErrorPanel({ errorKind, onRetry }: ServerErrorPanelProps) {
  const [retrying, setRetrying] = useState(false);
  const [failedRetries, setFailedRetries] = useState(0);
  const inFlight = useRef(false);
  const proxyHtml = errorKind === "html";

  const retry = async (manual: boolean) => {
    if (inFlight.current) return;
    inFlight.current = true;
    if (manual) setRetrying(true);
    try {
      await onRetry();
      setFailedRetries((n) => n + 1);
    } finally {
      inFlight.current = false;
      if (manual) setRetrying(false);
    }
  };
  const retryRef = useRef(retry);
  retryRef.current = retry;

  useEffect(() => {
    const auto = () => void retryRef.current(false);
    window.addEventListener("focus", auto);
    window.addEventListener("online", auto);
    return () => {
      window.removeEventListener("focus", auto);
      window.removeEventListener("online", auto);
    };
  }, []);

  const message = proxyHtml
    ? "The workspace proxy sent a sign-in page instead of Stapler Squad. Reload this page to sign in to the workspace again."
    : failedRetries > 0
      ? "Still can't reach the server"
      : "Stapler Squad isn't responding. The workspace may be asleep or the connection dropped.";

  return (
    <div className={stack}>
      <h1 className={styles.title}>{proxyHtml ? "Your workspace sign-in may have expired" : "Can't reach the server"}</h1>
      <p className={styles.noticeFailure} role="alert">
        <AlertCircle size={16} aria-hidden="true" />
        <span>{message}</span>
      </p>
      {proxyHtml && (
        <button type="button" className={actionButton} onClick={reloadAfterReauth}>{/* analytics-exempt */}
          Reload page
        </button>
      )}
      <button
        type="button"
        className={proxyHtml ? quietButton : actionButton}
        aria-busy={retrying}
        aria-disabled={retrying}
        onClick={() => void retry(true)}
      >
        {/* analytics-exempt */}
        {retrying ? "Retrying..." : "Retry"}
      </button>
      <p className={styles.hint}>Checking again when you return to this tab.</p>
    </div>
  );
}
