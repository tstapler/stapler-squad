import type { makeAuthContextValue as MakeAuthContextValue } from "@/test-utils/authContextMock";
import type { AuthContextValue } from "@/lib/contexts/AuthContext";

/** A token-mode status: auth on, signed out, status loaded, `local_code` login. */
export function tokenModeAuth(overrides: Partial<AuthContextValue> = {}): AuthContextValue {
  const { makeAuthContextValue } = jest.requireActual("@/test-utils/authContextMock") as { makeAuthContextValue: typeof MakeAuthContextValue };
  return makeAuthContextValue({
    authEnabled: true,
    authenticated: false,
    loadState: "ready",
    hasLoaded: true,
    loginMethods: ["local_code"],
    ...overrides,
  });
}
