"use client";

import { useEffect } from "react";
import { useSessionClock, type SessionClock, type SessionClockOptions } from "./useSessionClock";

/** Runs the 1 Hz clock and publishes it upward. Lazy-loaded so the countdown code stays out of first paint. */
export default function SessionClockDriver({ onClock, ...options }: SessionClockOptions & { onClock: (clock: SessionClock) => void }) {
  const { remainingSeconds, warning } = useSessionClock(options);
  useEffect(() => {
    onClock({ remainingSeconds, warning });
  }, [onClock, remainingSeconds, warning]);
  return null;
}
