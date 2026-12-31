import { Code, ConnectError } from "@connectrpc/connect";
import type { Interceptor } from "@connectrpc/connect";
import { runSessionExpired } from "@/lib/auth/authEvents";
import { safeNextPath } from "@/lib/auth/safeNextPath";
import { assignLocation } from "@/lib/nav";

/**
 * Get the API base URL for the application
 *
 * In production/test: Uses the current window location with /api prefix
 * In development: Falls back to localhost:8543/api
 *
 * This ensures tests running on port 8544 connect to the test server,
 * while development and production use appropriate URLs.
 * All ConnectRPC services are mounted under /api/ prefix.
 */
export function getApiBaseUrl(): string {
  // Explicit override always wins, even in the browser (e.g. `next dev`
  // running on its own port against a separately-ported backend).
  if (process.env.NEXT_PUBLIC_API_URL) {
    return process.env.NEXT_PUBLIC_API_URL;
  }

  // In browser environment
  if (typeof window !== 'undefined') {
    // Use the current origin (hostname + port) with /api prefix
    return window.location.origin + '/api';
  }

  // Fallback for server-side rendering or development
  return 'http://localhost:8543/api';
}

/** Where a signed-out visitor goes: login with the reason and, when worth returning to, the validated page. */
export function loginUrl(reason: string, currentPath: string): string {
  const next = safeNextPath(currentPath);
  const nextPart = next === "/" ? "" : `&next=${encodeURIComponent(next)}`;
  return `/login?reason=${encodeURIComponent(reason)}${nextPart}`;
}

/** Hard-navigates to the login page (a full load, so in-memory auth latches reset). */
export function navigateToLogin(reason: string): void {
  const { pathname, search, hash } = window.location;
  assignLocation(loginUrl(reason, `${pathname}${search}${hash}`));
}

function isAuthPath(url: string): boolean {
  try {
    return new URL(url, "http://same-origin.invalid").pathname.startsWith("/auth/");
  } catch {
    return false;
  }
}

/**
 * ConnectRPC interceptor for Code.Unauthenticated (HTTP 401): hands the expiry to the registered
 * overlay handler, else redirects to /login with `next`. Skips /login and /auth/* and fires once
 * per page load, so it cannot loop with the login page.
 */
export function createAuthInterceptor(): Interceptor {
  return (next) => async (req) => {
    try {
      return await next(req);
    } catch (err) {
      if (
        typeof window !== 'undefined' &&
        !window.location.pathname.startsWith('/login') &&
        !isAuthPath(req.url) &&
        err instanceof ConnectError &&
        err.code === Code.Unauthenticated
      ) {
        const { pathname, search, hash } = window.location;
        runSessionExpired("expired", safeNextPath(`${pathname}${search}${hash}`), () => navigateToLogin("expired"));
      }
      throw err;
    }
  };
}
