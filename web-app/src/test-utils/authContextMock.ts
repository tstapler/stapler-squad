import type { AuthContextValue } from "@/lib/contexts/AuthContext";

/** Safe default `useAuth()` value: auth off, signed out, status loaded. Override only what a test cares about. */
export function makeAuthContextValue(overrides: Partial<AuthContextValue> = {}): AuthContextValue {
  return {
    authEnabled: false,
    authenticated: false,
    hasCredentials: false,
    setupActive: false,
    loading: false,
    loadState: "ready",
    refresh: jest.fn().mockResolvedValue(undefined),
    logout: jest.fn().mockResolvedValue({ ok: true }),
    ...overrides,
  };
}
