import { Priority, type ReviewItem } from "@/gen/session/v1/types_pb";

/** The one wording for queue position, used by the header, tray, rows and live announcements. */
export function itemPositionLabel(position: number, total: number): string {
  return `Item ${position} of ${total}`;
}

/**
 * The one counting rule: an item "needs you" when its priority is not LOW; LOW items are informational.
 * The strip, the nav badge, the screen-reader announcement, the stepping order and auto-advance all read it
 * from here, so no surface can drift to a different total.
 */
export function needsDecision(item: Pick<ReviewItem, "priority">): boolean {
  return item.priority !== Priority.LOW;
}

export function needsDecisionCount(items: readonly Pick<ReviewItem, "priority">[]): number {
  return items.filter(needsDecision).length;
}

/** Needs-decision items first, informational after; each group keeps the list's own order. */
export function orderNeedsFirst<T extends Pick<ReviewItem, "priority">>(items: readonly T[]): T[] {
  return [...items.filter(needsDecision), ...items.filter((i) => !needsDecision(i))];
}

/** "3 need you" / "3 need you, 40 informational": the text for badges, tooltips and live regions. */
export function attentionSummary(items: readonly Pick<ReviewItem, "priority">[]): string {
  const need = needsDecisionCount(items);
  const info = items.length - need;
  const head = need === 0 ? "Nothing needs you" : `${need} ${need === 1 ? "needs" : "need"} you`;
  return info > 0 ? `${head}, ${info} informational` : head;
}
