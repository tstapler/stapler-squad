import type { RowKind } from "./reviewRowFields";

/**
 * What the queue detail shows first (R3 provisional pick). "ask" paints the ask panel and leaves the terminal
 * to an explicit Open terminal; "terminal" docks the ask above a connecting terminal; "split" is both at once.
 */
export type QueueDetailMode = "ask" | "terminal" | "split";

/** Detail pane width above which the terminal has room beside the ask (R1: the pane becomes a modal at 960 px and below). */
export const WIDE_DETAIL_QUERY = "(min-width: 961px)";

// Plan-review and owner-action entries open in the backlog, not in this detail, so only ReviewItem kinds appear.
const ASK_FIRST: ReadonlySet<RowKind> = new Set(["approval", "question"]);

/**
 * Terminal-first on a phone for every kind that is not an approval or question (stuck, error, idle, complete,
 * uncommitted): the ask panel still docks above the terminal, but the terminal is the evidence there.
 */
export function selectQueueDetailMode(kind: RowKind | undefined, wide: boolean): QueueDetailMode {
  if (wide) return "split";
  return kind && ASK_FIRST.has(kind) ? "ask" : "terminal";
}
