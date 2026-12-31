"use client";

import { createContext, useCallback, useContext, useMemo, useState } from "react";
import type { ReactNode } from "react";
import { lazyComponent } from "@/lib/lazy";
import { expiryWarning } from "./expiryWarning";
import type { SessionClock, SessionClockOptions } from "./useSessionClock";

const NO_CLOCK: SessionClock = { remainingSeconds: undefined, warning: "none" };
const SessionClockContext = createContext<SessionClock>(NO_CLOCK);
const SessionClockDriver = lazyComponent(() => import("./SessionClockDriver"));

/** Test seam: lets a test supply a synchronous clock instead of the lazy driver. */
export const SessionClockValueProvider = SessionClockContext.Provider;

/**
 * Holds the 1 Hz clock state. It sits below AuthContext, so its ticks re-render only components
 * that call `useSessionClockValue`; `children` keep their element identity and are not re-rendered.
 * The countdown itself lives in a lazy driver that mounts only for a session that expires.
 */
export function SessionClockProvider({ children, ...options }: SessionClockOptions & { children: ReactNode }) {
  const [published, setPublished] = useState<{ anchorKey: number; clock: SessionClock } | null>(null);
  const { expiresInSeconds, anchorKey } = options;
  const expires = expiresInSeconds !== undefined;
  // A session that stops expiring drops its last clock, so the next one never starts from it.
  if (!expires && published) setPublished(null);
  const onClock = useCallback((clock: SessionClock) => setPublished({ anchorKey, clock }), [anchorKey]);
  // Only a tick from the current anchor counts: a previous session's tick must not arm the expiry banner early.
  const current = published?.anchorKey === anchorKey ? published.clock : null;
  // Until the lazy driver publishes its first tick, show the server's value so the chip does not flash "Signed in".
  const initial = useMemo<SessionClock>(
    () => ({ remainingSeconds: expiresInSeconds, warning: expiryWarning(expiresInSeconds) }),
    // anchorKey: a refetch with an identical value still starts a fresh anchor
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [expiresInSeconds, anchorKey],
  );
  return (
    <SessionClockContext.Provider value={expires ? current ?? initial : NO_CLOCK}>
      {children}
      {/* keyed: a new anchor starts a fresh driver, so its first tick is never from the old countdown */}
      {expires && <SessionClockDriver key={anchorKey} {...options} onClock={onClock} />}
    </SessionClockContext.Provider>
  );
}

/** Live seconds until expiry and the warning level; undefined/none when the session does not expire. */
export function useSessionClockValue(): SessionClock {
  return useContext(SessionClockContext);
}
