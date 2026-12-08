/** Half-open [from, to) character range within one line's text. */
export interface CharRange {
  from: number;
  to: number;
}

export interface IntralineResult {
  old: CharRange[];
  new: CharRange[];
}

/** Pairs whose token LCS is larger than this are marked wholly changed rather than diffed (O(n·m) guard). */
const MAX_TOKENS = 400;

/** Words, whitespace runs and single punctuation characters, with their offsets. */
function tokenize(text: string): { text: string; from: number }[] {
  const out: { text: string; from: number }[] = [];
  for (const m of text.matchAll(/\w+|\s+|[^\w\s]/gu)) out.push({ text: m[0], from: m.index ?? 0 });
  return out;
}

function mergeRanges(ranges: CharRange[]): CharRange[] {
  const out: CharRange[] = [];
  for (const r of ranges) {
    const last = out[out.length - 1];
    if (last && last.to >= r.from) last.to = Math.max(last.to, r.to);
    else out.push({ ...r });
  }
  return out;
}

/**
 * Word-level change ranges between an old and a new line: tokens outside the longest
 * common token subsequence are changed. Ranges are merged across adjacent tokens, so
 * `foo(a, b)` → `foo(a, c)` marks just `b`/`c`.
 */
export function intralineDiff(oldText: string, newText: string): IntralineResult {
  const a = tokenize(oldText);
  const b = tokenize(newText);
  if (a.length > MAX_TOKENS || b.length > MAX_TOKENS) {
    return {
      old: oldText ? [{ from: 0, to: oldText.length }] : [],
      new: newText ? [{ from: 0, to: newText.length }] : [],
    };
  }

  // lcs[i][j] = LCS length of a[i:] and b[j:]
  const lcs: Uint16Array[] = Array.from({ length: a.length + 1 }, () => new Uint16Array(b.length + 1));
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      lcs[i][j] = a[i].text === b[j].text ? lcs[i + 1][j + 1] + 1 : Math.max(lcs[i + 1][j], lcs[i][j + 1]);
    }
  }

  const oldRanges: CharRange[] = [];
  const newRanges: CharRange[] = [];
  let i = 0;
  let j = 0;
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i].text === b[j].text) {
      i++;
      j++;
    } else if (j >= b.length || (i < a.length && lcs[i + 1][j] >= lcs[i][j + 1])) {
      oldRanges.push({ from: a[i].from, to: a[i].from + a[i].text.length });
      i++;
    } else {
      newRanges.push({ from: b[j].from, to: b[j].from + b[j].text.length });
      j++;
    }
  }
  return { old: mergeRanges(oldRanges), new: mergeRanges(newRanges) };
}

/** True when two lines differ only in whitespace. */
export function equalIgnoringWhitespace(a: string, b: string): boolean {
  return a.replace(/\s+/g, "") === b.replace(/\s+/g, "");
}
