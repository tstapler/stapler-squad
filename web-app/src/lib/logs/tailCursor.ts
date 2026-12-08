/**
 * Live-tail cursor for GetLogs. Position is tracked by timestamp, not by total
 * count: counts are not comparable across filters, windows or log rotation.
 */

import { timestampDate, timestampFromDate, type Timestamp } from "@bufbuild/protobuf/wkt";
import type { LogEntry } from "@/gen/session/v1/session_pb";

/** Re-read window: lines can reach the file slightly out of timestamp order. */
const OVERLAP_MS = 2000;

const millis = (t: Timestamp) => timestampDate(t).getTime();

const key = (e: LogEntry) => `${e.timestamp?.seconds}.${e.timestamp?.nanos}|${e.level}|${e.message}`;

/**
 * The start_time for the next poll: just before the newest held line, never
 * before the window start or `floorMs` (below which lines were never held).
 */
export function pollStart(held: LogEntry[], windowStartMs?: number, floorMs?: number): Timestamp | undefined {
  let newest: number | undefined;
  for (let i = held.length - 1; i >= 0 && i >= held.length - 50; i--) {
    const t = held[i].timestamp;
    if (t && (newest === undefined || millis(t) > newest)) newest = millis(t);
  }
  const bounds = [newest === undefined ? undefined : newest - OVERLAP_MS, windowStartMs, floorMs];
  const defined = bounds.filter((b): b is number => b !== undefined);
  return defined.length > 0 ? timestampFromDate(new Date(Math.max(...defined))) : undefined;
}

/** How many of `held` a query starting at `since` would match again. */
export function countSince(held: LogEntry[], since?: Timestamp): number {
  return held.filter((e) => !since || !e.timestamp || millis(e.timestamp) >= millis(since)).length;
}

/** The oldest timestamp among `held`, if any carries one. */
export function oldestMillis(held: LogEntry[]): number | undefined {
  const first = held.find((e) => e.timestamp)?.timestamp;
  return first ? millis(first) : undefined;
}

/** The lines of `polled` not already in `held`, counting repeated identical lines. */
export function unseenLines(held: LogEntry[], polled: LogEntry[], since?: Timestamp): LogEntry[] {
  const seen = new Map<string, number>();
  for (const e of held) {
    if (since && e.timestamp && millis(e.timestamp) < millis(since)) continue;
    seen.set(key(e), (seen.get(key(e)) ?? 0) + 1);
  }
  return polled.filter((e) => {
    const left = seen.get(key(e)) ?? 0;
    if (left === 0) return true;
    seen.set(key(e), left - 1);
    return false;
  });
}
