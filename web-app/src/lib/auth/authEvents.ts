// Session-expiry events: one handler registry shared by the 401 interceptor and the clock expiry.

export type SessionExpiredReason = "expired";
export type SessionExpiredHandler = (event: { reason: SessionExpiredReason }) => void;

let handler: SessionExpiredHandler | null = null;
// Module state, not sessionStorage: it must reset on reload, or a second expiry would go unnoticed.
let notifiedFor: string | null = null;
let signingOut = false;

/** While true, expiry events are dropped: a 401 racing a deliberate logout must not navigate. */
export function setSigningOut(value: boolean): void {
  signingOut = value;
}

/** Registers the overlay handler (last one wins); returns the function that removes it. */
export function onSessionExpired(fn: SessionExpiredHandler): () => void {
  handler = fn;
  return () => {
    if (handler === fn) handler = null;
  };
}

/**
 * Runs the registered handler, or `fallback` when none is registered, at most once per page load
 * for the same `next`. Returns false when it was suppressed as a repeat.
 */
export function runSessionExpired(reason: SessionExpiredReason, next: string, fallback: () => void): boolean {
  if (signingOut || notifiedFor === next) return false;
  notifiedFor = next;
  if (handler) handler({ reason });
  else fallback();
  return true;
}

/** A status fetch returned `authenticated: true`: the next expiry is a new event. */
export function markSessionAuthenticated(): void {
  notifiedFor = null;
}

/** Seam over `window.location.reload`, which jsdom will not let a test stub. */
export const reauthReload = {
  reload: (): void => window.location.reload(),
};

/** After a re-sign-in: a full reload clears the `markAuthRequired` and parked latches (ADR-003). */
export function reloadAfterReauth(): void {
  reauthReload.reload();
}
