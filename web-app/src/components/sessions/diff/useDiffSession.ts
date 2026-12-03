"use client";

import { useCallback, useMemo, useState } from "react";
import type { DiffFile } from "@/lib/utils/parseDiff";
import { fileContentHash, loadViewed, saveViewed, viewedPaths, type ViewedMarks } from "@/lib/diff/viewedFiles";

interface SessionState {
  sessionKey?: string;
  marks: ViewedMarks;
  activeHunk: number | null;
}

const freshState = (sessionKey?: string): SessionState => ({
  sessionKey,
  marks: sessionKey ? loadViewed(sessionKey) : new Map(),
  activeHunk: null,
});

/** The Diff tab state that belongs to one session: "Viewed" marks and the hunk cursor. */
export function useDiffSession(sessionKey: string | undefined, files: DiffFile[]) {
  const [stored, setState] = useState(() => freshState(sessionKey));
  let state = stored;
  // Reset during render so the new session never sees (or overwrites) the old one's state.
  if (stored.sessionKey !== sessionKey) {
    state = freshState(sessionKey);
    setState(state);
  }

  const hashes = useMemo(() => new Map(files.map((f) => [f.filename, fileContentHash(f)])), [files]);
  const viewed = useMemo(() => viewedPaths(state.marks, hashes), [state.marks, hashes]);

  const toggleViewed = useCallback(
    (path: string) =>
      setState((cur) => {
        const hash = hashes.get(path);
        if (hash === undefined) return cur;
        const marks = new Map(cur.marks);
        if (marks.get(path) === hash) marks.delete(path);
        else marks.set(path, hash);
        if (cur.sessionKey) saveViewed(cur.sessionKey, marks);
        return { ...cur, marks };
      }),
    [hashes],
  );

  const moveHunk = useCallback(
    (next: (current: number | null) => number | null) => setState((cur) => ({ ...cur, activeHunk: next(cur.activeHunk) })),
    [],
  );

  return { viewed, toggleViewed, activeHunk: state.activeHunk, moveHunk };
}
