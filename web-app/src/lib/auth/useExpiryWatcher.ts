import { useEffect, useRef } from "react";
import { navigateToLogin } from "@/lib/config";
import { runSessionExpired } from "./authEvents";
import { safeNextPath } from "./safeNextPath";

interface ExpiryWatcherInput {
  authenticated: boolean;
  /** Only a settled status counts: a failed refetch keeps the last state and must not look like expiry. */
  settled: boolean;
  /** True while the user is signing out on purpose. */
  suppressed: () => boolean;
}

/**
 * Runs the session-expired handler (the same one a 401 runs) when a status that was authenticated
 * becomes unauthenticated. This covers WebSocket-only pages that never make a ConnectRPC call; a
 * confirming refetch that is still authenticated changes nothing, so it never fires.
 */
export function useExpiryWatcher({ authenticated, settled, suppressed }: ExpiryWatcherInput): void {
  const wasAuthenticated = useRef(false);
  useEffect(() => {
    if (!settled) return;
    const expired = wasAuthenticated.current && !authenticated;
    wasAuthenticated.current = authenticated;
    if (!expired || suppressed() || window.location.pathname.startsWith("/login")) return;
    const { pathname, search, hash } = window.location;
    runSessionExpired("expired", safeNextPath(`${pathname}${search}${hash}`), () => navigateToLogin("expired"));
  }, [authenticated, settled, suppressed]);
}
