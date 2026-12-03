import type { DiffHunk, DiffFile } from "@/lib/utils/parseDiff";
import { equalIgnoringWhitespace, intralineDiff, type CharRange } from "./intraline";

export interface LineAnnotation {
  /** Word-level changed ranges within this line's text (prefix stripped). */
  ranges: CharRange[];
  /** The line's counterpart differs only in whitespace and "ignore whitespace" is on: render it as unchanged. */
  whitespaceOnly: boolean;
}

const NONE: LineAnnotation = { ranges: [], whitespaceOnly: false };

/**
 * Per-line intra-line annotations for a hunk, parallel to `hunk.lines`. A run of deletes
 * followed by adds is paired index-by-index (the same pairing split view uses); unpaired
 * lines are wholly changed and get no ranges.
 */
export function annotateHunk(hunk: DiffHunk, ignoreWhitespace: boolean): LineAnnotation[] {
  const { lines } = hunk;
  const out: LineAnnotation[] = lines.map(() => NONE);
  let i = 0;
  while (i < lines.length) {
    if (lines[i].type === "context") {
      i++;
      continue;
    }
    const deletes: number[] = [];
    const adds: number[] = [];
    while (i < lines.length && lines[i].type === "delete") deletes.push(i++);
    while (i < lines.length && lines[i].type === "add") adds.push(i++);
    for (let k = 0; k < Math.min(deletes.length, adds.length); k++) {
      const oldText = lines[deletes[k]].content.slice(1);
      const newText = lines[adds[k]].content.slice(1);
      if (ignoreWhitespace && equalIgnoringWhitespace(oldText, newText)) {
        out[deletes[k]] = { ranges: [], whitespaceOnly: true };
        out[adds[k]] = { ranges: [], whitespaceOnly: true };
        continue;
      }
      const diff = intralineDiff(oldText, newText);
      out[deletes[k]] = { ranges: diff.old, whitespaceOnly: false };
      out[adds[k]] = { ranges: diff.new, whitespaceOnly: false };
    }
  }
  return out;
}

/** Lines between the previous hunk's end (or the file start) and hunk `hi` that the diff does not show. */
export function hiddenLinesAbove(file: DiffFile, hi: number): number {
  const h = file.changes[hi];
  if (h.oldLines === 0 && h.oldStart === 0) return 0; // new file: nothing above
  const prev = file.changes[hi - 1];
  return Math.max(0, prev ? h.oldStart - (prev.oldStart + prev.oldLines) : h.oldStart - 1);
}

/** Lines the file would put on screen, context included; decides whether it is too large to render eagerly. */
export function renderedLineCount(file: DiffFile): number {
  return file.changes.reduce((n, h) => n + h.lines.length, 0);
}
