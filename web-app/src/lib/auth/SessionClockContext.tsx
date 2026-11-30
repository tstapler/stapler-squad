"use client";

import { createContext, useContext } from "react";
import type { ReactNode } from "react";
import { useSessionClock, type SessionClock, type SessionClockOptions } from "./useSessionClock";

const SessionClockContext = createContext<SessionClock>({ remainingSeconds: undefined, warning: "none" });

/**
 * Owns the 1 Hz clock state. It sits below AuthContext, so its ticks re-render only components
 * that call `useSessionClockValue`; `children` keep their element identity and are not re-rendered.
 */
export function SessionClockProvider({ children, ...options }: SessionClockOptions & { children: ReactNode }) {
  const clock = useSessionClock(options);
  return <SessionClockContext.Provider value={clock}>{children}</SessionClockContext.Provider>;
}

/** Live seconds until expiry and the warning level; undefined/none when the session does not expire. */
export function useSessionClockValue(): SessionClock {
  return useContext(SessionClockContext);
}
