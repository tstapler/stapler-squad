"use client";
// +feature: auth:expiry-banner

import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, Clock } from "lucide-react";
import { useSessionClockValue } from "@/lib/auth/SessionClockContext";
import { AUTH_CHIP_SELECTOR, clockTime, expiryDate, hasCountdown } from "@/lib/auth/sessionDisplay";
import { useAuth } from "@/lib/contexts/AuthContext";
import { visuallyHidden } from "@/styles/a11y.css";
import { SignInCommand } from "./SignInCommandLazy";
import * as styles from "./ExpiryBanner.css";

/** A tab hidden at least this long may have slept through the expiry: re-check status before warning. */
const SUSPEND_RECHECK_MS = 60_000;

type Threshold = "soon" | "imminent";
const SPOKEN: Record<Threshold, string> = { soon: "Session ends in 10 minutes", imminent: "Session ends in 2 minutes" };

/**
 * Non-modal warning at 10 and 2 minutes before expiry. The screen reader hears the two thresholds (and a
 * one-time "extended" message) through one persistent live region; the visible countdown is never live.
 */
export function ExpiryBanner({ onAnnounce }: { onAnnounce?: (text: string) => void } = {}) {
  const { authenticated, method, expiresInSeconds, refresh } = useAuth();
  const { remainingSeconds, warning } = useSessionClockValue();
  const [dismissed, setDismissed] = useState<ReadonlySet<Threshold>>(new Set());
  const [showCommand, setShowCommand] = useState(false);
  const [verifying, setVerifying] = useState(false);
  const [ownAnnouncement, setAnnouncement] = useState("");
  const announce = onAnnounce ?? setAnnouncement;
  const lastAnnounced = useRef<Threshold | null>(null);
  const hiddenAt = useRef<number | null>(null);
  const bannerRef = useRef<HTMLDivElement>(null);
  const dismissRef = useRef<HTMLButtonElement>(null);

  const live = expiresInSeconds === undefined ? undefined : remainingSeconds;
  const threshold: Threshold | null = authenticated && hasCountdown(method, live) && (warning === "soon" || warning === "imminent") ? warning : null;

  // After a long suspend the clock may be wrong: fetch status first and let the warning decide on fresh data.
  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === "hidden") {
        hiddenAt.current = performance.now();
        return;
      }
      const since = hiddenAt.current;
      hiddenAt.current = null;
      if (since === null || performance.now() - since < SUSPEND_RECHECK_MS) return;
      setVerifying(true);
      void refresh().finally(() => setVerifying(false));
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => document.removeEventListener("visibilitychange", onVisibility);
  }, [refresh]);

  useEffect(() => {
    if (verifying) return;
    if (threshold !== null && threshold !== lastAnnounced.current) {
      lastAnnounced.current = threshold;
      announce(SPOKEN[threshold]);
    } else if (threshold === null && warning === "none" && lastAnnounced.current !== null && authenticated && live !== undefined) {
      lastAnnounced.current = null;
      announce(`Session extended until ${clockTime(expiryDate(live))}`);
    }
  }, [threshold, warning, verifying, authenticated, live, announce]);

  const visible = threshold !== null && !verifying && !dismissed.has(threshold);

  // Publish the banner height so focused content is never scrolled underneath it (scroll-padding-top).
  useEffect(() => {
    const root = document.documentElement;
    const el = bannerRef.current;
    root.style.setProperty("--expiry-banner-height", el ? `${el.offsetHeight}px` : "0px");
    return () => {
      root.style.removeProperty("--expiry-banner-height");
    };
  }, [visible, showCommand]);

  const dismiss = useCallback(() => {
    if (threshold === null) return;
    const hadFocus = document.activeElement === dismissRef.current;
    setDismissed((prev) => new Set(prev).add(threshold));
    if (!hadFocus) return;
    // The chip is not rendered below 900px; the main region is the next sensible home for focus.
    (document.querySelector<HTMLElement>(AUTH_CHIP_SELECTOR) ?? document.getElementById("main-content"))?.focus();
  }, [threshold]);

  return (
    <>
      {!onAnnounce && (
        <div className={visuallyHidden} role="status" aria-live="polite" aria-atomic="true" data-testid="expiry-announcer">
          {ownAnnouncement}
        </div>
      )}
      {visible && threshold !== null && live !== undefined && (
        <div ref={bannerRef} className={styles.banner} data-testid="expiry-banner">
          <div className={styles.headline}>
            {threshold === "imminent" ? <AlertTriangle size={18} aria-hidden="true" /> : <Clock size={18} aria-hidden="true" />}
            <p className={`${styles.message} ${threshold === "imminent" ? styles.messageImminent : ""}`}>
              {`${SPOKEN[threshold]} (at ${clockTime(expiryDate(live))}).`}
            </p>
            <div className={styles.actions}>
              <button type="button" className={styles.bannerButton} aria-expanded={showCommand} onClick={() => setShowCommand((s) => !s)}>
                {/* analytics-exempt */}
                Show sign-in command
              </button>
              <button ref={dismissRef} type="button" className={styles.bannerButton} onClick={dismiss}>
                {/* analytics-exempt */}
                Dismiss
              </button>
            </div>
          </div>
          {showCommand && (
            <div className={styles.commandPanel}>
              <p>Run this on the workspace to start a new session:</p>
              <SignInCommand testId="expiry-command" nameInput="when-unset" />
              <p>{`Your current session keeps working until ${clockTime(expiryDate(live))}.`}</p>
            </div>
          )}
        </div>
      )}
    </>
  );
}
