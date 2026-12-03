import type { TokenSpan } from "@/lib/highlight/types";
import type { CharRange } from "./intraline";

export interface LineSegment {
  text: string;
  /** Syntax-token class, if any. */
  className?: string;
  /** Inside an intra-line changed range. */
  changed: boolean;
}

/**
 * Cuts one line into pieces at every syntax-token and changed-range boundary.
 * `spans` are offsets relative to the line start (callers rebase hunk offsets).
 */
export function segmentLine(text: string, spans: TokenSpan[], changed: CharRange[]): LineSegment[] {
  if (text === "") return [];
  const cuts = new Set<number>([0, text.length]);
  for (const s of spans) {
    cuts.add(Math.min(Math.max(s.from, 0), text.length));
    cuts.add(Math.min(Math.max(s.to, 0), text.length));
  }
  for (const r of changed) {
    cuts.add(Math.min(Math.max(r.from, 0), text.length));
    cuts.add(Math.min(Math.max(r.to, 0), text.length));
  }
  const points = [...cuts].sort((x, y) => x - y);
  const out: LineSegment[] = [];
  for (let k = 0; k < points.length - 1; k++) {
    const from = points[k];
    const to = points[k + 1];
    const span = spans.find((s) => s.from <= from && s.to >= to);
    out.push({
      text: text.slice(from, to),
      className: span?.className,
      changed: changed.some((r) => r.from <= from && r.to >= to),
    });
  }
  return out;
}
