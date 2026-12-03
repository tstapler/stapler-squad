import type { Highlighter, TokenSpan } from "@/lib/highlight/types";
import type { DiffLine } from "@/lib/utils/parseDiff";

export interface HunkTokens {
  /** Offset of each line's text (prefix stripped) within the tokenized hunk text. */
  lineStarts: number[];
  /** Spans overlapping each line, bucketed once so rendering a line doesn't rescan the hunk's spans. */
  spansByLine: TokenSpan[][];
}

/** Index of the last line whose start is <= offset (lineStarts is ascending). */
function lineIndexAt(lineStarts: number[], offset: number): number {
  let lo = 0;
  let hi = lineStarts.length - 1;
  while (lo < hi) {
    const mid = (lo + hi + 1) >> 1;
    if (lineStarts[mid] <= offset) lo = mid;
    else hi = mid - 1;
  }
  return lo;
}

function bucketSpansByLine(spans: TokenSpan[], lineStarts: number[]): TokenSpan[][] {
  const buckets: TokenSpan[][] = lineStarts.map(() => []);
  for (const span of spans) {
    if (span.to <= span.from) continue;
    for (let li = lineIndexAt(lineStarts, span.from); li < lineStarts.length && lineStarts[li] < span.to; li++) {
      buckets[li].push(span);
    }
  }
  return buckets;
}

/** Tokenizes one hunk's text; null when the language is unknown or tokenizing fails (highlighting is cosmetic). */
export async function tokenizeHunk(
  hunkLines: DiffLine[],
  languageId: string,
  highlighter: Highlighter,
): Promise<HunkTokens | null> {
  const lineStarts: number[] = [];
  let offset = 0;
  const text = hunkLines
    .map((l) => {
      lineStarts.push(offset);
      const t = l.content.slice(1);
      offset += t.length + 1;
      return t;
    })
    .join("\n");
  try {
    const spans = await highlighter.tokenize({ startLine: 1, endLine: hunkLines.length, text }, languageId);
    return spans.length > 0 ? { lineStarts, spansByLine: bucketSpansByLine(spans, lineStarts) } : null;
  } catch {
    return null;
  }
}

/** Spans of line `li` rebased so offsets are relative to the line's own text. */
export function lineSpans(tokens: HunkTokens | undefined, li: number): TokenSpan[] {
  const start = tokens?.lineStarts[li];
  if (!tokens || start === undefined) return [];
  return tokens.spansByLine[li].map((s) => ({ ...s, from: s.from - start, to: s.to - start }));
}
