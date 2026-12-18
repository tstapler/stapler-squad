"use client";

import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";
import { itemPositionLabel } from "./queueCounting";

export interface RovingRowProps {
  ref: (el: HTMLElement | null) => void;
  tabIndex: 0 | -1;
  onKeyDown: (e: KeyboardEvent<HTMLElement>) => void;
  onFocus: () => void;
  "aria-keyshortcuts": string;
}

interface Options {
  enabled: boolean;
  /** Quiet period before the position is announced, so rapid stepping announces once. */
  debounceMs?: number;
  /** True for a row this operator just acted on: its removal is not "resolved elsewhere" and is not announced. */
  actedOnHere?: (id: string) => boolean;
  /** "Item N of M" denominator when the sequence is longer than the rows (questions and plans follow the queue). */
  total?: number;
}

const MOVES: Record<string, "next" | "prev" | "first" | "last"> = {
  ArrowDown: "next",
  j: "next",
  ArrowUp: "prev",
  k: "prev",
  Home: "first",
  End: "last",
};

/**
 * Roving tabindex over queue rows: one tab stop, arrows and j/k move. Handlers sit on the rows, so typing
 * in a terminal or input elsewhere never reaches them; IME composition and modified keys are ignored.
 * Focus recovery after a row is removed is `useFocusRestoreOnRemoval`'s job; this hook retargets the tab
 * stop and announces it.
 */
export function useRovingRows(ids: readonly string[], { enabled, debounceMs = 400, actedOnHere, total }: Options) {
  const acted = useRef(actedOnHere);
  acted.current = actedOnHere;
  const [activeId, setActiveId] = useState<string | null>(null);
  const [announced, setAnnounced] = useState({ message: "", version: 0 });
  const elements = useRef(new Map<string, HTMLElement>());
  const previousIds = useRef<readonly string[]>(ids);
  const resolvedNote = useRef(false);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const announce = useCallback(
    (message: string) => {
      if (timer.current) clearTimeout(timer.current);
      // A new version re-mounts the live text, so the same position announced twice in a row is still spoken.
      timer.current = setTimeout(() => setAnnounced((prev) => ({ message, version: prev.version + 1 })), debounceMs);
    },
    [debounceMs]
  );

  useEffect(() => () => { if (timer.current) clearTimeout(timer.current); }, []);

  useEffect(() => {
    if (!enabled) return;
    const before = previousIds.current;
    previousIds.current = ids;
    if (activeId === null || ids.includes(activeId) || ids.length === 0) return;
    const position = Math.min(Math.max(before.indexOf(activeId), 0), ids.length - 1);
    setActiveId(ids[position]);
    const active = document.activeElement;
    const focusInList = !active || active === document.body || [...elements.current.values()].includes(active as HTMLElement);
    if (focusInList && !acted.current?.(activeId)) {
      resolvedNote.current = true;
      announce(`Resolved elsewhere. ${itemPositionLabel(position + 1, ids.length)}`);
    }
  }, [ids, activeId, enabled, announce]);

  // Order and membership come from the mounted rows: tiers can be collapsed and grouping reorders rows.
  const mountedInDomOrder = () =>
    [...elements.current.entries()]
      .sort(([, a], [, b]) => (a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING ? -1 : 1))
      .map(([id]) => id);

  const [tabStop, setTabStop] = useState<string | undefined>(undefined);
  // Runs every commit on purpose: row mounts (tier expand, regroup) change DOM order without changing state.
  // The setState is guarded, so it converges in one pass.
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (!enabled) return;
    const desired = activeId !== null && elements.current.has(activeId) ? activeId : mountedInDomOrder()[0];
    if (desired !== tabStop) setTabStop(desired);
  });

  const getRowProps = (id: string): RovingRowProps => ({
    ref: (el) => { if (el) elements.current.set(id, el); else elements.current.delete(id); },
    tabIndex: !enabled || id === tabStop ? 0 : -1,
    onFocus: () => {
      if (!enabled) return;
      setActiveId(id);
      const prefix = resolvedNote.current ? "Resolved elsewhere. " : "";
      resolvedNote.current = false;
      // Position counts the whole queue in the detail's own order, so "Item N of M" reads the same everywhere.
      announce(`${prefix}${itemPositionLabel(ids.indexOf(id) + 1, Math.max(total ?? 0, ids.length))}`);
    },
    onKeyDown: (e) => {
      if (!enabled || e.target !== e.currentTarget) return;
      if (e.altKey || e.ctrlKey || e.metaKey) return;
      if (e.nativeEvent.isComposing || e.keyCode === 229) return;
      const move = MOVES[e.key];
      if (!move) return;
      e.preventDefault();
      const order = mountedInDomOrder();
      const index = order.indexOf(id);
      const target = { next: index + 1, prev: index - 1, first: 0, last: order.length - 1 }[move];
      elements.current.get(order[Math.min(Math.max(target, 0), order.length - 1)])?.focus();
    },
    "aria-keyshortcuts": "ArrowDown ArrowUp Home End j k",
  });

  return { getRowProps, announcement: announced.message, announcementVersion: announced.version, activeId };
}
