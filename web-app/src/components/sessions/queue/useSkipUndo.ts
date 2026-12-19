"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { COPY } from "./queueFeedback";

export const UNDO_WINDOW_MS = 6000;

export type SkipNotice =
  | { kind: "skipped"; count: number }
  | { kind: "cannotUndo" }
  | { kind: "partial"; failed: number }
  | { kind: "elsewhere"; count: number };

interface Options {
  /** Does the real skip; resolves with the ids the server refused. Called once per batch, after the undo window. */
  commit: (ids: string[]) => Promise<{ failed: string[] }>;
  /** True while the item is still waiting in the queue, so Undo can tell "resolved elsewhere" from "restorable". */
  isQueued: (id: string) => boolean;
  windowMs?: number;
}

/**
 * Skip that can be taken back: the rows leave the list at once but the server write waits for the undo
 * window. A newer skip, unmount or a page hide commits the pending batch early rather than dropping it.
 */
export function useSkipUndo({ commit, isQueued, windowMs = UNDO_WINDOW_MS }: Options) {
  const [hidden, setHidden] = useState<readonly string[]>([]);
  const [notice, setNotice] = useState<SkipNotice | null>(null);
  const pending = useRef<{ ids: string[]; timer: ReturnType<typeof setTimeout> } | null>(null);
  const live = useRef({ commit, isQueued });
  live.current = { commit, isQueued };
  const mounted = useRef(true);

  const flush = useCallback(() => {
    const batch = pending.current;
    if (!batch) return;
    clearTimeout(batch.timer);
    pending.current = null;
    // The Undo offer ends when the commit starts; a newer batch's notice is left alone when this one settles.
    setNotice((n) => (n?.kind === "skipped" ? null : n));
    const settle = (next: SkipNotice | null) => {
      if (!mounted.current) return;
      // Committed rows have left the store by now; refused ones must come back, so all ids stop being hidden.
      setHidden((prev) => prev.filter((id) => !batch.ids.includes(id)));
      if (next && !pending.current) setNotice(next);
    };
    void live.current.commit(batch.ids).then(
      ({ failed }) => settle(failed.length > 0 ? { kind: "partial", failed: failed.length } : null),
      () => settle({ kind: "partial", failed: batch.ids.length }),
    );
  }, []);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      flush();
    };
  }, [flush]);

  useEffect(() => {
    const onHide = () => { if (document.visibilityState === "hidden") flush(); };
    document.addEventListener("visibilitychange", onHide);
    return () => document.removeEventListener("visibilitychange", onHide);
  }, [flush]);

  const skip = useCallback((ids: string[]) => {
    if (ids.length === 0) return;
    flush();
    setHidden((prev) => [...prev, ...ids]);
    setNotice({ kind: "skipped", count: ids.length });
    pending.current = { ids, timer: setTimeout(flush, windowMs) };
  }, [flush, windowMs]);

  const undo = useCallback((): string[] => {
    const batch = pending.current;
    if (!batch) return [];
    clearTimeout(batch.timer);
    pending.current = null;
    const restorable = batch.ids.filter((id) => live.current.isQueued(id));
    setHidden((prev) => prev.filter((id) => !batch.ids.includes(id)));
    setNotice(restorable.length > 0 ? null : { kind: "cannotUndo" });
    return restorable;
  }, []);

  const dismiss = useCallback(() => setNotice(null), []);
  const hiddenIds = useMemo(() => new Set(hidden), [hidden]);
  const canUndo = notice?.kind === "skipped";
  return { hiddenIds, notice, canUndo, skip, undo, dismiss };
}

export function skipNoticeText(notice: SkipNotice): string {
  switch (notice.kind) {
    case "skipped": return notice.count === 1 ? "Skipped 1 item" : `Skipped ${notice.count} items`;
    case "cannotUndo": return COPY.cannotUndo;
    case "partial": return `${notice.failed} could not be skipped`;
    case "elsewhere": return notice.count === 1 ? COPY.resolvedElsewhere : `${COPY.resolvedElsewhere} (${notice.count} items)`;
  }
}
