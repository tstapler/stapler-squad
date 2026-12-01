"use client";

import { createContext, useContext, useState } from "react";
import type { ReactNode } from "react";
import { lazyComponent } from "@/lib/lazy";
import type { SessionClock, SessionClockOptions } from "./useSessionClock";

const NO_CLOCK: SessionClock = { remainingSeconds: undefined, warning: "none" };
const SessionClockContext = createContext<SessionClock>(NO_CLOCK);
const SessionClockDriver = lazyComponent(() => import("./SessionClockDriver"));

/**
 * Holds the 1 Hz clock state. It sits below AuthContext, so its ticks re-render only components
 * that call `useSessionClockValue`; `children` keep their element identity and are not re-rendered.
 * The countdown itself lives in a lazy driver that mounts only for a session that expires.
 */
export function SessionClockProvider({ children, ...options }: SessionClockOptions & { children: ReactNode }) {
  const [clock, setClock] = useState<SessionClock>(NO_CLOCK);
  const expires = options.expiresInSeconds !== undefined;
  return (
    <SessionClockContext.Provider value={expires ? clock : NO_CLOCK}>
      {children}
      {expires && <SessionClockDriver {...options} onClock={setClock} />}
    </SessionClockContext.Provider>
  );
}

/** Live seconds until expiry and the warning level; undefined/none when the session does not expire. */
export function useSessionClockValue(): SessionClock {
  return useContext(SessionClockContext);
}
