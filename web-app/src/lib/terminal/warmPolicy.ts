/** Pure policy for review-queue stream warming (ADR-040 decision 3, ADR-042): which items, and when to skip. */

/** Next items warmed ahead; the previous item is always warmed too (cap 3 in all). */
export type WarmCap = 0 | 1 | 2;

/**
 * Items to warm, nearest first: the next `cap` items after the selection, then the previous one. With nothing
 * selected the queue head is warmed. The selected item itself is never included (it has a real stream).
 */
export function computeWarmSet(ids: readonly string[], selectedId: string | null, cap: WarmCap): string[] {
  if (cap === 0 || ids.length === 0) return [];
  if (selectedId === null) return ids.slice(0, cap);
  const at = ids.indexOf(selectedId);
  if (at < 0) return [];
  const out = ids.slice(at + 1, at + 1 + cap);
  if (at > 0) out.push(ids[at - 1]);
  return out;
}

export interface WarmEnvironment {
  hidden: boolean;
  saveData: boolean;
}

/** A hidden tab or a data-saver connection gets no speculative work. */
export function shouldSkipWarm(env: WarmEnvironment): boolean {
  return env.hidden || env.saveData;
}

export function readWarmEnvironment(): WarmEnvironment {
  const conn = typeof navigator === "undefined" ? undefined : (navigator as Navigator & { connection?: { saveData?: boolean } }).connection;
  return { hidden: typeof document !== "undefined" && document.hidden, saveData: conn?.saveData === true };
}
