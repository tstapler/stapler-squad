export type ExpiryWarning = "none" | "soon" | "imminent" | "expired";

/** At or below this the session is "ending soon" (the banner's first threshold). */
export const SOON_SECONDS = 600;
const IMMINENT_SECONDS = 120;

/**
 * Maps remaining seconds to a warning level. At 0 it stays `imminent` until a confirming status
 * refetch has said the session is really gone (`confirmedExpired`), so a clock that ran fast or a
 * silently renewed session never shows as expired.
 */
export function expiryWarning(remainingSeconds: number | undefined, confirmedExpired = false): ExpiryWarning {
  if (remainingSeconds === undefined || remainingSeconds > SOON_SECONDS) return "none";
  if (remainingSeconds > IMMINENT_SECONDS) return "soon";
  if (remainingSeconds > 0) return "imminent";
  return confirmedExpired ? "expired" : "imminent";
}
