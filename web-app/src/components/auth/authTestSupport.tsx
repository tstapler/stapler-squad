import type { ReactNode } from "react";
import { SessionClockProvider } from "@/lib/auth/SessionClockContext";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";
import { makeAuthContextValue } from "@/test-utils/authContextMock";

/** A signed-in `local_code` status; override only what a test cares about. */
export function signedInAuth(overrides: Partial<AuthContextValue> = {}): AuthContextValue {
  return makeAuthContextValue({
    authEnabled: true,
    authenticated: true,
    hasLoaded: true,
    method: "local_code",
    expiresInSeconds: 2520,
    ...overrides,
  });
}

/** Provides the live session clock for `auth`, anchored once (bump `anchorKey` to model a refetch). */
export function WithClock({ auth, anchorKey = 1, children }: { auth: AuthContextValue; anchorKey?: number; children: ReactNode }) {
  return (
    <SessionClockProvider expiresInSeconds={auth.authenticated ? auth.expiresInSeconds : undefined} anchorKey={anchorKey} confirm={async () => true}>
      {children}
    </SessionClockProvider>
  );
}
