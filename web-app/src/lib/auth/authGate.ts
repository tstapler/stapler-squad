import type { AuthLoadState } from "@/lib/contexts/AuthContext";

interface AuthGateInput {
  loading: boolean;
  loadState?: AuthLoadState;
  /** True once any status fetch has succeeded. */
  hasLoaded?: boolean;
  authEnabled: boolean;
  authenticated: boolean;
}

/**
 * Whether API calls may start: auth is off or the user is signed in. Before any status has loaded, a
 * failed fetch must not read as "auth is off". After one has, a failed refresh keeps the last known
 * state, so open streams are not torn down by a blip.
 */
export function canCallApi({ loading, loadState, hasLoaded, authEnabled, authenticated }: AuthGateInput): boolean {
  const neverSettled = loadState === "error" && !hasLoaded;
  return !loading && !neverSettled && (!authEnabled || authenticated);
}
