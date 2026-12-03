import type { TokenSpan } from "@/lib/highlight/types";
import type { CharRange } from "./intraline";

export interface LineSegment {
  text: string;
  /** Syntax-token class, if any. */
  className?: string;
  /** Inside an intra-line changed range. */
  changed: boolean;
}

/** Longer lines (minified bundles, data blobs) render as plain text. */
export const MAX_HIGHLIGHT_LINE = 5000;

/** Returns a lookup for the first range covering [from, to); `from` must not decrease between calls. */
function coverCursor<T extends CharRange>(ranges: T[]): (from: number, to: number) => T | undefined {
  const sorted = ranges.map((r) => ({ from: r.from, r })).sort((x, y) => x.from - y.from);
  let at = 0;
  return (from, to) => {
    while (at < sorted.length && sorted[at].r.to <= from) at++;
    for (let k = at; k < sorted.length && sorted[k].from <= from; k++) {
      if (sorted[k].r.to >= to) return sorted[k].r;
    }
    return undefined;
  };
}

/**
 * Cuts one line into pieces at every syntax-token and changed-range boundary.
 * `spans` are offsets relative to the line start (callers rebase hunk offsets) and must not
 * nest deeply: the walk is linear only while few ranges overlap one position.
 */
export function segmentLine(text: string, spans: TokenSpan[], changed: CharRange[]): LineSegment[] {
  if (text === "") return [];
  if (text.length > MAX_HIGHLIGHT_LINE) return [{ text, changed: false }];
  const cuts = new Set<number>([0, text.length]);
  const clamp = (n: number) => Math.min(Math.max(n, 0), text.length);
  for (const list of [spans, changed]) {
    for (const r of list) cuts.add(clamp(r.from)).add(clamp(r.to));
  }
  const points = [...cuts].sort((x, y) => x - y);
  const spanAt = coverCursor(spans);
  const changeAt = coverCursor(changed);
  const out: LineSegment[] = [];
  for (let k = 0; k < points.length - 1; k++) {
    const from = points[k];
    const to = points[k + 1];
    out.push({ text: text.slice(from, to), className: spanAt(from, to)?.className, changed: !!changeAt(from, to) });
  }
  return out;
}
