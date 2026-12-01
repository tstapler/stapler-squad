"use client";

import { useEffect, useRef, useState } from "react";
import { AlertTriangle } from "lucide-react";
import * as styles from "./SessionExpiredOverlay.css";

/** Collapsed form of the expired overlay: the page stays readable and selectable, one button brings the dialog back. */
export function SessionExpiredBar({ onReopen }: { onReopen: () => void }) {
  const ref = useRef<HTMLDivElement>(null);
  // A live region announces changes, not its first render: mount it empty, then fill it.
  const [text, setText] = useState("");
  useEffect(() => setText("Session ended."), []);
  // Same variable the expiry banner publishes, so focused content is not scrolled under the bar.
  useEffect(() => {
    const root = document.documentElement;
    root.style.setProperty("--expiry-banner-height", `${ref.current?.offsetHeight ?? 0}px`);
    return () => {
      root.style.removeProperty("--expiry-banner-height");
    };
  }, []);
  return (
    <div ref={ref} className={styles.bar} role="status" data-testid="session-expired-bar">
      <AlertTriangle size={18} aria-hidden="true" />
      <span>{text}</span>
      <button type="button" className={styles.barButton} onClick={onReopen}>
        {/* analytics-exempt */}
        Sign in again
      </button>
    </div>
  );
}
