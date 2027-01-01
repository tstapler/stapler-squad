/**
 * The one ordered sequence the dense review queue steps through (UX P3): queue sessions first, in list order,
 * then "Needs you" entries (or, with `ask_owner` off, owner-action
 * questions), then plan reviews. Detail Prev/Next, `[`/`]`, the tray stepper and "Item N of M"
 * all read this, so stepping never skips a lane entry and the counts agree.
 */

export type SequenceKind = "session" | "needs-you" | "owner-action" | "plan-review";

export interface SequenceEntry {
  /** `<kind>:<id>`: stable across reorders and unique even when a session and a backlog item share an id. */
  key: string;
  kind: SequenceKind;
  id: string;
  label: string;
  /** Set for the non-session kinds: the backlog item they open (they leave the page, as the lane entries do). */
  backlogItemId?: string;
}

export type QueueSequence = readonly SequenceEntry[];

export interface SequenceInputs {
  sessions: readonly { id: string; title: string }[];
  ownerActions: readonly { id: string; itemId?: string; label: string }[];
  plans: readonly { id: string; title: string }[];
  /** "Needs you" entries, keyed by one of their row ids; they open on the page. */
  needsYou?: readonly { id: string; label: string }[];
}

export const sequenceKey = (kind: SequenceKind, id: string) => `${kind}:${id}`;

/** Duplicate keys keep their first occurrence; owner-action requests with no backlog item cannot be opened and are dropped. */
export function buildQueueSequence({ sessions, ownerActions, plans, needsYou = [] }: SequenceInputs): QueueSequence {
  const seen = new Set<string>();
  const out: SequenceEntry[] = [];
  const add = (entry: SequenceEntry) => {
    if (seen.has(entry.key)) return;
    seen.add(entry.key);
    out.push(entry);
  };
  for (const s of sessions) add({ key: sequenceKey("session", s.id), kind: "session", id: s.id, label: s.title });
  for (const n of needsYou) add({ key: sequenceKey("needs-you", n.id), kind: "needs-you", id: n.id, label: n.label });
  for (const o of ownerActions) {
    if (o.itemId) add({ key: sequenceKey("owner-action", o.id), kind: "owner-action", id: o.id, label: o.label, backlogItemId: o.itemId });
  }
  for (const p of plans) add({ key: sequenceKey("plan-review", p.id), kind: "plan-review", id: p.id, label: p.title, backlogItemId: p.id });
  return out;
}

/** 1-based position of `key`, or 0 when it is not in the sequence. */
export function sequencePosition(sequence: QueueSequence, key: string | null): number {
  return key === null ? 0 : sequence.findIndex((e) => e.key === key) + 1;
}

/**
 * The entry one step from `currentKey`, wrapping at both ends; undefined when there is nowhere to go.
 * Nothing open (`null`): either direction opens the first entry. Open entry gone (resolved or removed while
 * stepping): `lastIndex` is where it sat, so next lands on whatever slid into that slot and previous on the one
 * before it; without it next is the first entry and previous the last.
 */
export function stepTarget(
  sequence: QueueSequence, currentKey: string | null, direction: 1 | -1, lastIndex?: number
): SequenceEntry | undefined {
  const n = sequence.length;
  if (n === 0) return undefined;
  if (currentKey === null) return sequence[0];
  const index = sequence.findIndex((e) => e.key === currentKey);
  if (index >= 0) return n === 1 ? undefined : sequence[(index + direction + n) % n];
  if (lastIndex === undefined) return direction === 1 ? sequence[0] : sequence[n - 1];
  if (direction === 1) return sequence[Math.min(lastIndex, n - 1)];
  return sequence[lastIndex - 1 < 0 ? n - 1 : Math.min(lastIndex - 1, n - 1)];
}
