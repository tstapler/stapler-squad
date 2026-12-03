"use client";

import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { parseDiff } from "@/lib/utils/parseDiff";
import { CONTEXT_SERVER_DEFAULT } from "@/lib/diff/contextLines";
import { buildHunkList, hunkDomId, stepHunkIndex } from "@/lib/diff/diffNavigation";
import { useShortcut } from "@/lib/shortcuts/useShortcut";
import { RichDiff } from "./diff/RichDiff";
import { useDiffPrefs } from "./diff/useDiffPrefs";
import { loadViewed, pruneViewed, saveViewed } from "@/lib/diff/viewedFiles";
import { LezerHighlighter } from "./files/engine/LezerHighlighter";
import { detectLanguage } from "./FileContentViewer";
import { pane } from "./DiffPane.css";

interface DiffPaneProps {
  content: string;
  added: number;
  removed: number;
  loading?: boolean;
  onRefresh?: () => void;
  contextLines?: number;
  onContextLinesChange?: (contextLines: number) => void;
  header?: ReactNode;
  /** Namespaces the persisted "Viewed" checkmarks; without it they last only for this mount. */
  sessionKey?: string;
  /** Take keyboard focus on mount so n/p/s work immediately; set when the user just opened the pane. */
  autoFocus?: boolean;
}

/**
 * RichDiff plus the stateful behaviour that makes it navigable: hunk
 * cursor, n/p/s shortcuts (scoped to the "diff" shortcut context by this pane
 * holding focus), persisted display prefs, per-session "Viewed" marks and Lezer syntax highlighting.
 */
export function DiffPane({
  content,
  added,
  removed,
  loading,
  onRefresh,
  contextLines,
  onContextLinesChange,
  header,
  sessionKey,
  autoFocus = false,
}: DiffPaneProps) {
  const paneRef = useRef<HTMLDivElement>(null);
  const highlighter = useMemo(() => new LezerHighlighter(), []);
  const { prefs, set: setPrefs } = useDiffPrefs();
  const [viewed, setViewed] = useState<Set<string>>(new Set());
  const [activeHunk, setActiveHunk] = useState<number | null>(null);

  const files = useMemo(() => parseDiff(content), [content]);
  const hunks = useMemo(() => buildHunkList(files), [files]);

  // Context expansion lives in shared session state; don't leave "Expand all" sticky after this view goes away.
  const contextChangeRef = useRef(onContextLinesChange);
  contextChangeRef.current = onContextLinesChange;
  useEffect(() => () => contextChangeRef.current?.(CONTEXT_SERVER_DEFAULT), []);

  // n/p only dispatch while focus is inside a [data-context="diff"] element.
  useEffect(() => {
    if (autoFocus) paneRef.current?.focus({ preventScroll: true });
  }, [autoFocus]);

  const navigate = useCallback(
    (direction: "next" | "prev") => setActiveHunk((cur) => stepHunkIndex(cur, hunks.length, direction)),
    [hunks.length],
  );
  const next = useCallback(() => navigate("next"), [navigate]);
  const prev = useCallback(() => navigate("prev"), [navigate]);
  const toggleMode = useCallback(() => setPrefs.viewMode((m) => (m === "unified" ? "split" : "unified")), [setPrefs]);
  const toggleSidebar = useCallback(() => setPrefs.sidebarOpen((o) => !o), [setPrefs]);
  const toggleWrap = useCallback(() => setPrefs.wrap((w) => !w), [setPrefs]);

  useEffect(() => {
    if (sessionKey) setViewed(loadViewed(sessionKey));
  }, [sessionKey]);

  // Forget marks for files that left the diff; skipped while empty so a loading/refresh blip keeps them.
  useEffect(() => {
    if (!sessionKey || files.length === 0) return;
    setViewed((cur) => {
      const kept = pruneViewed(cur, files.map((f) => f.filename));
      if (kept !== cur) saveViewed(sessionKey, kept);
      return kept;
    });
  }, [sessionKey, files]);

  const toggleViewed = useCallback(
    (path: string) =>
      setViewed((cur) => {
        const next = new Set(cur);
        if (!next.delete(path)) next.add(path);
        if (sessionKey) saveViewed(sessionKey, next);
        return next;
      }),
    [sessionKey],
  );

  useShortcut("diff.hunk.next", { key: "n", context: "diff", label: "Next change", action: next });
  useShortcut("diff.hunk.prev", { key: "p", context: "diff", label: "Previous change", action: prev });
  useShortcut("diff.hunk.next.j", { key: "j", context: "diff", label: "Next change (alt)", action: next, hidden: true });
  useShortcut("diff.hunk.prev.k", { key: "k", context: "diff", label: "Previous change (alt)", action: prev, hidden: true });
  useShortcut("diff.sidebar.toggle", { key: "b", context: "diff", label: "Toggle file sidebar", action: toggleSidebar });
  useShortcut("diff.wrap.toggle", { key: "w", context: "diff", label: "Toggle line wrapping", action: toggleWrap });
  useShortcut("diff.view.toggle", { key: "s", context: "diff", label: "Toggle split / unified view", action: toggleMode });

  // A refresh can shrink the hunk list under the cursor; an out-of-range index just means "none".
  const activeRef = activeHunk === null ? undefined : hunks[activeHunk];
  const activeHunkId = activeRef ? hunkDomId(activeRef.fileIndex, activeRef.hunkIndex) : null;

  return (
    <div ref={paneRef} className={pane} data-context="diff" tabIndex={0} role="region" aria-label="Diff" data-testid="diff-pane">
      {header}
      <RichDiff
        content={content}
        added={added}
        removed={removed}
        loading={loading}
        onRefresh={onRefresh}
        prefs={prefs}
        setPrefs={setPrefs}
        viewed={viewed}
        onToggleViewed={toggleViewed}
        activeHunkId={activeHunkId}
        onPrevHunk={prev}
        onNextHunk={next}
        highlighter={highlighter}
        languageForFile={detectLanguage}
        contextLines={contextLines}
        onContextLinesChange={onContextLinesChange}
      />
    </div>
  );
}
