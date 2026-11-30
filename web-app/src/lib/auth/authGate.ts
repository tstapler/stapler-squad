import type { AuthLoadState } from "@/lib/contexts/AuthContext";

interface AuthGateInput {
  loading: boolean;
  loadState?: AuthLoadState;
  authEnabled: boolean;
  authenticated: boolean;
}

/**
 * Whether API calls may start: status settled without error, and either auth is off or the user is
 * signed in. A failed status fetch (`error`) leaves `authEnabled` at its last value, which must never
 * read as "auth is off".
 */
export function canCallApi({ loading, loadState, authEnabled, authenticated }: AuthGateInput): boolean {
  return !loading && loadState !== "error" && (!authEnabled || authenticated);
}
