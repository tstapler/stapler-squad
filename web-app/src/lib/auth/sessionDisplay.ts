// One wording source for how a session is shown: chip, popover, More-sheet row and overlay.
import type { AuthMethod } from "./passkey";

const HOUR = 3600;
/** Above this, the countdown is noise: show plain "Signed in". */
export const COUNTDOWN_MAX_SECONDS = 48 * HOUR;
export { SOON_SECONDS } from "./expiryWarning";

/** Marks the header/drawer chip so other components can return focus to it (the menu id is per-instance). */
export const AUTH_CHIP_SELECTOR = "button[data-auth-chip]";

/** Has a layout box: `display:none` (the header chip below 900px) leaves no client rects. */
function isRendered(el: HTMLElement): boolean {
  return el.getClientRects().length > 0 || el.offsetParent !== null;
}

/**
 * Moves focus to the first auth chip that is actually visible (header and drawer each render one), else to the
 * main region. Falls back when the chip refused focus, e.g. because it sits in an inert subtree.
 */
export function focusAuthChipOrMain(): void {
  const chip = Array.from(document.querySelectorAll<HTMLElement>(AUTH_CHIP_SELECTOR)).find(isRendered);
  chip?.focus();
  if (!chip || document.activeElement !== chip) document.getElementById("main-content")?.focus();
}

export function methodLabel(method: AuthMethod | undefined): { long: string; short: string | null } {
  switch (method) {
    case "local_code":
      return { long: "Sign-in link", short: "link" };
    case "passkey":
      return { long: "Passkey", short: "passkey" };
    case "token":
      return { long: "API token", short: "API token" };
    default:
      return { long: "Signed in", short: null };
  }
}

/** True when a countdown should be shown: the session expires and not in more than 48 hours. */
export function hasCountdown(method: AuthMethod | undefined, remainingSeconds: number | undefined): remainingSeconds is number {
  return method !== "token" && remainingSeconds !== undefined && remainingSeconds <= COUNTDOWN_MAX_SECONDS;
}

/** Whole minutes, rounded up, so a displayed value only changes once per minute. */
function minutesLeft(remainingSeconds: number): number {
  return Math.min(59, Math.max(1, Math.ceil(remainingSeconds / 60)));
}

/** Coarse chip text: "11h", "42m", "<1m". */
export function chipTime(remainingSeconds: number): string {
  if (remainingSeconds >= HOUR) return `${Math.floor(remainingSeconds / HOUR)}h`;
  if (remainingSeconds < 60) return "<1m";
  return `${minutesLeft(remainingSeconds)}m`;
}

function plural(n: number, unit: string): string {
  return `${n} ${unit}${n === 1 ? "" : "s"}`;
}

/** Spoken form for the chip's accessible name: "42 minutes", "11 hours", "less than a minute". */
export function spokenTime(remainingSeconds: number): string {
  if (remainingSeconds >= HOUR) return plural(Math.floor(remainingSeconds / HOUR), "hour");
  if (remainingSeconds < 60) return "less than a minute";
  return plural(minutesLeft(remainingSeconds), "minute");
}

/** Short relative form for the popover: "42 min", "11 h". */
export function shortTime(remainingSeconds: number): string {
  if (remainingSeconds >= HOUR) return `${Math.floor(remainingSeconds / HOUR)} h`;
  if (remainingSeconds < 60) return "<1 min";
  return `${minutesLeft(remainingSeconds)} min`;
}

const timeFormat = () => new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" });
const weekdayTimeFormat = () => new Intl.DateTimeFormat(undefined, { weekday: "short", hour: "2-digit", minute: "2-digit" });

/** Local clock time, with the weekday when it is not today ("Thu 02:15"). */
export function clockTime(at: Date, now: Date = new Date()): string {
  const sameDay = at.getFullYear() === now.getFullYear() && at.getMonth() === now.getMonth() && at.getDate() === now.getDate();
  return (sameDay ? timeFormat() : weekdayTimeFormat()).format(at);
}

export function expiryDate(remainingSeconds: number, now: number = Date.now()): Date {
  // Whole seconds: the live countdown and Date.now() drift apart by sub-second jitter.
  return new Date(Math.round((now + remainingSeconds * 1000) / 1000) * 1000);
}
