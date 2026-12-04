"use client";

import React, {
  createContext,
  useMemo,
  useContext,
  useEffect,
  useState,
  useCallback,
  useRef,
} from "react";
import {
  getAuthStatus,
  logout as doLogout,
  type AuthMethod,
  type AuthStatus,
  type AuthStatusErrorKind,
  AuthStatusError,
  type LoginMethod,
} from "@/lib/auth/passkey";
import { openAuthChannel, type AuthChannel } from "@/lib/auth/authChannel";
import { markSessionAuthenticated, setSigningOut } from "@/lib/auth/authEvents";
import { SessionClockProvider } from "@/lib/auth/SessionClockContext";
import { REFRESH_FLOOR_MS } from "@/lib/auth/refreshFloor";
import { lazyComponent } from "@/lib/lazy";
import { assignLocation } from "@/lib/nav";
import { closeAllClientSockets } from "@/lib/transport/socketRegistry";

const loadExpiryWatcher = () => import("@/lib/auth/ExpiryWatcher");
const ExpiryWatcher = lazyComponent(loadExpiryWatcher);

/** Floor between focus- or visibility-triggered status refreshes (REQ-12). */
export const AUTH_REFRESH_INTERVAL_MS = REFRESH_FLOOR_MS;

/** `fresh` waits for any in-flight fetch, then runs one more, so the result cannot predate the caller (e.g. a just-set cookie). */
export interface RefreshOptions {
  fresh?: boolean;
}

export type AuthLoadState = "loading" | "ready" | "error";

interface AuthState {
  /** Whether the server has passkey auth enabled at all. */
  authEnabled: boolean;
  /** Whether the current user is authenticated. */
  authenticated: boolean;
  /** Whether any passkeys are registered (false → first-time setup). */
  hasCredentials: boolean;
  /** Whether a bootstrap setup token is currently active. */
  setupActive: boolean;
  /** True while the initial status check is in flight. */
  loading: boolean;
  /** True once any status fetch has succeeded; a later failure keeps the last known values. */
  hasLoaded?: boolean;
  /** `error` means the last status fetch failed; the other fields then hold the last known values. */
  loadState?: AuthLoadState;
  /** Why the last fetch failed, when `loadState` is `error`. */
  errorKind?: AuthStatusErrorKind;
  /** How the current session was established. */
  method?: AuthMethod;
  /** Seconds left at the last status fetch; see `remainingSeconds` for the live value. */
  expiresInSeconds?: number;
  /** Absent means a legacy server: treat as passkey only. */
  loginMethods?: LoginMethod[];
  /** Server's path to the local-token header file. Untrusted input until the sign-in command builder allowlists it (B2). */
  localTokenHeaderHint?: string;
  /** Set only for a signed-in session on a proxy host: the address passkeys here are tied to. */
  passkeyRpId?: string;
}

export interface AuthContextValue extends AuthState {
  /** Re-check auth status (call after login/register). Resolves to the fresh `authenticated`, or undefined when the fetch failed. */
  refresh: (options?: RefreshOptions) => Promise<boolean | undefined>;
  /**
   * Close this tab's sockets, revoke the session, then go to the login page. `ok:false` leaves the page
   * as it is, with its streams already closed: the caller must offer a retry (no reload).
   */
  logout: () => Promise<{ ok: boolean; error?: unknown }>;
  /** The floor between focus refreshes, exposed so tests can drive it with fake timers. */
  refreshIntervalMs?: number;
}

const AuthContext = createContext<AuthContextValue | null>(null);

const INITIAL_STATE: AuthState = {
  authEnabled: false,
  authenticated: false,
  hasCredentials: false,
  setupActive: false,
  loading: true,
  loadState: "loading",
};

function stateFromStatus(status: AuthStatus): AuthState {
  return {
    authEnabled: status.auth_enabled,
    authenticated: status.authenticated,
    hasCredentials: status.has_credentials,
    setupActive: status.setup_active,
    loading: false,
    loadState: "ready",
    hasLoaded: true,
    method: status.method,
    expiresInSeconds: status.expires_in_seconds,
    loginMethods: status.login_methods,
    localTokenHeaderHint: status.local_token_header_hint,
    passkeyRpId: status.passkey_rp_id,
  };
}

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [state, setState] = useState<AuthState>(INITIAL_STATE);
  const [fetchCount, setFetchCount] = useState(0);
  const lastFetchAt = useRef<number | null>(null);
  const channel = useRef<AuthChannel | null>(null);

  const inFlightFetch = useRef<Promise<boolean | undefined> | null>(null);

  /**
   * Fetches status and resolves to its `authenticated`, or undefined when the fetch failed. Callers that
   * overlap (focus refresh, expiry banner, clock confirm on wake) share one request.
   */
  const fetchStatus = useCallback((fresh = false): Promise<boolean | undefined> => {
    const pending = inFlightFetch.current;
    if (pending && fresh) return pending.then(() => fetchStatus(false));
    if (pending) return pending;
    lastFetchAt.current = performance.now();
    const run = (async (): Promise<boolean | undefined> => {
      try {
        const status = await getAuthStatus();
        if (status.authenticated) markSessionAuthenticated();
        setState(stateFromStatus(status));
        setFetchCount((n) => n + 1);
        return status.authenticated;
      } catch (err) {
        // A failed fetch says nothing about whether auth is on: keep the last known state.
        const errorKind = err instanceof AuthStatusError ? err.kind : "network";
        setState((prev) => ({ ...prev, loading: false, loadState: "error", errorKind }));
        return undefined;
      }
    })().finally(() => {
      inFlightFetch.current = null;
    });
    inFlightFetch.current = run;
    return run;
  }, []);

  const refresh = useCallback((options?: RefreshOptions) => fetchStatus(options?.fresh === true), [fetchStatus]);

  const refreshIfDue = useCallback(() => {
    const last = lastFetchAt.current;
    if (last !== null && performance.now() - last < AUTH_REFRESH_INTERVAL_MS) return;
    void fetchStatus();
  }, [fetchStatus]);

  const logout = useCallback(async () => {
    setSigningOut(true);
    closeAllClientSockets();
    try {
      const accepted = await doLogout();
      if (!accepted) throw new Error("logout was not accepted by the server");
    } catch (error) {
      setSigningOut(false);
      return { ok: false, error };
    }
    channel.current?.notifySignedOut();
    assignLocation("/login?reason=signed_out");
    return { ok: true };
  }, []);

  useEffect(() => {
    void fetchStatus();
  }, [fetchStatus]);

  // Another tab signing out is only a hint to refetch; the focus refresh stays the fallback.
  useEffect(() => {
    const opened = openAuthChannel(() => void fetchStatus());
    channel.current = opened;
    return () => {
      opened.close();
      channel.current = null;
    };
  }, [fetchStatus]);

  useEffect(() => {
    const onVisibility = () => {
      if (document.visibilityState === "visible") refreshIfDue();
    };
    window.addEventListener("focus", refreshIfDue);
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      window.removeEventListener("focus", refreshIfDue);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [refreshIfDue]);

  // Armed on the first authenticated status so the lazy watcher is mounted before any expiry it must see.
  const [watcherArmed, setWatcherArmed] = useState(false);
  if (state.authenticated && !watcherArmed) setWatcherArmed(true);

  // Warm the watcher chunk once auth is known to be on, so it is ready before a session can end.
  useEffect(() => {
    if (state.authEnabled) void loadExpiryWatcher().catch(() => undefined);
  }, [state.authEnabled]);

  const confirm = useCallback(async () => (await fetchStatus()) !== false, [fetchStatus]);

  const value = useMemo<AuthContextValue>(
    () => ({ ...state, refresh, logout, refreshIntervalMs: AUTH_REFRESH_INTERVAL_MS }),
    [state, refresh, logout],
  );

  return (
    <AuthContext.Provider value={value}>
      <SessionClockProvider
        expiresInSeconds={state.authenticated ? state.expiresInSeconds : undefined}
        anchorKey={fetchCount}
        confirm={confirm}
      >
        {children}
      </SessionClockProvider>
      {watcherArmed && <ExpiryWatcher authenticated={state.authenticated} settled={state.loadState === "ready"} />}
    </AuthContext.Provider>
  );
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) {
    throw new Error("useAuth must be used within AuthProvider");
  }
  return ctx;
}
