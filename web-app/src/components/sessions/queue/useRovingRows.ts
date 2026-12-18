"use client";

import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from "react";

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
export function useRovingRows(ids: readonly string[], { enabled, debounceMs = 400 }: Options) {
  const [activeId, setActiveId] = useState<string | null>(null);
  const [announcement, setAnnouncement] = useState("");
  const elements = useRef(new Map<string, HTMLElement>());
  const previousIds = useRef<readonly string[]>(ids);
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const announce = useCallback(
    (message: string) => {
      if (timer.current) clearTimeout(timer.current);
      timer.current = setTimeout(() => setAnnouncement(message), debounceMs);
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
    announce(`Resolved elsewhere. Item ${position + 1} of ${ids.length}`);
  }, [ids, activeId, enabled, announce]);

  const tabStop = activeId !== null && ids.includes(activeId) ? activeId : ids[0];

  const focusIndex = useCallback((index: number) => {
    const id = ids[index];
    if (id !== undefined) elements.current.get(id)?.focus();
  }, [ids]);

  const getRowProps = (id: string): RovingRowProps => ({
    ref: (el) => { if (el) elements.current.set(id, el); else elements.current.delete(id); },
    tabIndex: !enabled || id === tabStop ? 0 : -1,
    onFocus: () => {
      if (!enabled) return;
      setActiveId(id);
      announce(`Item ${ids.indexOf(id) + 1} of ${ids.length}`);
    },
    onKeyDown: (e) => {
      if (!enabled || e.target !== e.currentTarget) return;
      if (e.altKey || e.ctrlKey || e.metaKey) return;
      if (e.nativeEvent.isComposing || e.keyCode === 229) return;
      const move = MOVES[e.key];
      if (!move) return;
      e.preventDefault();
      const index = ids.indexOf(id);
      const target = { next: index + 1, prev: index - 1, first: 0, last: ids.length - 1 }[move];
      focusIndex(Math.min(Math.max(target, 0), ids.length - 1));
    },
    "aria-keyshortcuts": "ArrowDown ArrowUp j k",
  });

  return { getRowProps, announcement };
}
