import { useCallback, useEffect, useRef, useState } from "react";
import { expiryWarning, type ExpiryWarning } from "./expiryWarning";

const TICK_MS = 1000;
/** Floor between status refetches: focus refreshes and retries of a confirming refetch. */
export const REFRESH_FLOOR_MS = 30_000;

export interface SessionClockOptions {
  /** `expires_in_seconds` from the latest status; undefined means no expiry (or signed out). */
  expiresInSeconds: number | undefined;
  /** Changes on every status fetch, so an identical value still re-anchors the countdown. */
  anchorKey: number;
  /** Re-fetches status; resolves true when the session is still authenticated. */
  confirm: () => Promise<boolean>;
}

export interface SessionClock {
  remainingSeconds: number | undefined;
  warning: ExpiryWarning;
}

/**
 * Counts down from the server's `expires_in_seconds` using `performance.now()`, so a changed
 * system clock cannot skew it and ticking costs no requests. When the count reaches 0, or the tab
 * wakes from suspend with 0 left, it re-fetches status once before reporting `expired`.
 */
export function useSessionClock({ expiresInSeconds, anchorKey, confirm }: SessionClockOptions): SessionClock {
  const anchor = useRef({ at: performance.now(), seconds: expiresInSeconds });
  const [now, setNow] = useState(() => performance.now());
  // Re-anchoring changes only the ref; this bump forces the render that reads it.
  const [, setAnchorVersion] = useState(0);
  const [confirmedExpired, setConfirmedExpired] = useState(false);
  const confirming = useRef(false);
  const lastConfirmAt = useRef<number | null>(null);
  const confirmRef = useRef(confirm);
  confirmRef.current = confirm;

  useEffect(() => {
    anchor.current = { at: performance.now(), seconds: expiresInSeconds };
    setNow(performance.now());
    setAnchorVersion((v) => v + 1);
    setConfirmedExpired(false);
    lastConfirmAt.current = null;
  }, [expiresInSeconds, anchorKey]);

  const remainingAt = useCallback((at: number): number | undefined => {
    const { at: anchoredAt, seconds } = anchor.current;
    if (seconds === undefined) return undefined;
    return Math.max(0, Math.ceil(seconds - (at - anchoredAt) / 1000));
  }, []);

  const confirmIfExpired = useCallback(
    (at: number) => {
      if (remainingAt(at) !== 0 || confirming.current) return;
      // Offline, or a status that stays at 0 seconds: retry at the floor, not every tick.
      if (lastConfirmAt.current !== null && at - lastConfirmAt.current < REFRESH_FLOOR_MS) return;
      lastConfirmAt.current = at;
      confirming.current = true;
      confirmRef.current()
        .then((stillAuthenticated) => {
          if (!stillAuthenticated) setConfirmedExpired(true);
        })
        .catch(() => undefined)
        .finally(() => {
          confirming.current = false;
        });
    },
    [remainingAt],
  );

  useEffect(() => {
    if (expiresInSeconds === undefined) return undefined;
    const recompute = () => {
      const at = performance.now();
      setNow(at);
      confirmIfExpired(at);
    };
    const onVisible = () => {
      if (document.visibilityState === "visible") recompute();
    };
    const timer = setInterval(recompute, TICK_MS);
    document.addEventListener("visibilitychange", onVisible);
    window.addEventListener("pageshow", recompute);
    return () => {
      clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisible);
      window.removeEventListener("pageshow", recompute);
    };
  }, [expiresInSeconds, anchorKey, confirmIfExpired]);

  const remainingSeconds = remainingAt(now);
  return { remainingSeconds, warning: expiryWarning(remainingSeconds, confirmedExpired) };
}
