"use client";

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { parseDiff } from "@/lib/utils/parseDiff";
import { buildHunkList, hunkDomId } from "@/lib/diff/diffNavigation";
import { CONTEXT_SERVER_DEFAULT, CONTEXT_WHOLE_FILE } from "@/lib/diff/contextLines";
import { shownContext } from "@/lib/diff/annotateHunk";
import type { DiffContextProps, DiffHighlightProps, DiffRendererProps, DiffViewMode } from "@/components/shared/DiffRenderer";
import {
  container as stateContainer,
  loading as loadingClass,
  empty as emptyClass,
  emptyHint,
  errorState,
  errorRetryButton,
} from "@/components/shared/DiffRenderer.css";
import { DiffFileSection } from "./DiffFileSection";
import { DiffSidebar } from "./DiffSidebar";
import { DiffSettingsMenu } from "./DiffSettingsMenu";
import type { DiffPrefs, useDiffPrefs } from "./useDiffPrefs";
import * as css from "./RichDiff.css";

type SharedDiffProps = Pick<
  DiffRendererProps,
  "content" | "added" | "removed" | "loading" | "error" | "onRefresh" | "activeHunkId" | "onPrevHunk" | "onNextHunk"
>;

export interface RichDiffProps extends SharedDiffProps, DiffHighlightProps, DiffContextProps {
  prefs: DiffPrefs;
  setPrefs: ReturnType<typeof useDiffPrefs>["set"];
  viewed: Set<string>;
  onToggleViewed: (path: string) => void;
  /** The context request `content` answers; unlike `contextLines` it never runs ahead of the content. */
  contentContextLines?: number;
}

/** Context lines added per expand click. */
const CONTEXT_STEP = 10;
const HUNK_ID = /^diff-hunk-(\d+)-\d+$/;

export function RichDiff(p: RichDiffProps) {
  const { prefs, setPrefs, contextLines = CONTEXT_SERVER_DEFAULT, onContextLinesChange } = p;
  const diff = useMemo(() => parseDiff(p.content), [p.content]);
  // Hunk edges understate the context in short files, where no edge runs the full length.
  const context = useMemo(() => Math.max(shownContext(diff), p.contentContextLines ?? 0), [diff, p.contentContextLines]);
  const hunkIds = useMemo(() => buildHunkList(diff).map((r) => hunkDomId(r.fileIndex, r.hunkIndex)), [diff]);
  const activeHunkFile = p.activeHunkId ? Number(HUNK_ID.exec(p.activeHunkId)?.[1] ?? NaN) : NaN;
  const activeHunkNumber = p.activeHunkId ? hunkIds.indexOf(p.activeHunkId) + 1 || null : null;

  const rootRef = useRef<HTMLDivElement>(null);
  const fileRefs = useRef<(HTMLDivElement | null)[]>([]);
  const registerRef = useCallback((i: number, el: HTMLDivElement | null) => {
    fileRefs.current[i] = el;
  }, []);

  // The user's own fold/unfold choices; a file without one is folded exactly when it is viewed.
  const [folds, setFolds] = useState<Map<string, boolean>>(new Map());
  const viewedRef = useRef(p.viewed);
  viewedRef.current = p.viewed;
  const [forced, setForced] = useState<Set<number>>(new Set());
  const [activeFile, setActiveFile] = useState<number | null>(null);
  const [jump, setJump] = useState<{ fileIndex: number; hunkId?: string; n: number } | null>(null);

  const revealFile = useCallback(
    (fileIndex: number, hunkId?: string) => {
      const path = diff[fileIndex]?.filename;
      if (path === undefined) return;
      setFolds((f) => ((f.get(path) ?? viewedRef.current.has(path)) ? new Map(f).set(path, false) : f));
      setForced((f) => (f.has(fileIndex) ? f : new Set(f).add(fileIndex)));
      setActiveFile(fileIndex);
      setJump((j) => ({ fileIndex, hunkId, n: (j?.n ?? 0) + 1 }));
    },
    [diff],
  );

  // File indices are only meaningful for one parse of the diff.
  useEffect(() => {
    setForced((f) => (f.size ? new Set() : f));
    setActiveFile(null);
  }, [diff]);

  // Prev/Next difference: bring the hunk's file on-screen (expanded and rendered) first.
  // Keyed on the id alone so a refetch or context expansion doesn't yank the scroll back.
  const revealRef = useRef(revealFile);
  revealRef.current = revealFile;
  useEffect(() => {
    const m = p.activeHunkId ? HUNK_ID.exec(p.activeHunkId) : null;
    if (m && p.activeHunkId) revealRef.current(Number(m[1]), p.activeHunkId);
  }, [p.activeHunkId]);

  useEffect(() => {
    if (!jump) return;
    const reduceMotion = window.matchMedia?.("(prefers-reduced-motion: reduce)").matches;
    const opts: ScrollIntoViewOptions = { block: jump.hunkId ? "nearest" : "start", behavior: reduceMotion ? "auto" : "smooth" };
    // Hunk ids repeat across mounted renderers, so look inside this root only.
    const target = jump.hunkId ? rootRef.current?.querySelector(`[data-hunk-id="${jump.hunkId}"]`) : null;
    (target ?? fileRefs.current[jump.fileIndex])?.scrollIntoView?.(opts);
  }, [jump]);

  const toggleCollapsed = useCallback(
    (path: string) => setFolds((f) => new Map(f).set(path, !(f.get(path) ?? viewedRef.current.has(path)))),
    [],
  );

  const onToggleViewedRef = useRef(p.onToggleViewed);
  onToggleViewedRef.current = p.onToggleViewed;
  const toggleViewed = useCallback((path: string) => {
    // GitHub-style: marking viewed folds the file away; un-marking brings it back.
    setFolds((f) => {
      const next = new Map(f);
      next.delete(path);
      return next;
    });
    onToggleViewedRef.current(path);
  }, []);

  const wholeFile = contextLines === CONTEXT_WHOLE_FILE;
  const expandContext = useCallback(
    () => onContextLinesChange?.((contextLines > 0 ? contextLines : 3) + CONTEXT_STEP),
    [contextLines, onContextLinesChange],
  );
  const expandAll = useCallback(() => onContextLinesChange?.(CONTEXT_WHOLE_FILE), [onContextLinesChange]);
  const toggleWholeFile = () => onContextLinesChange?.(wholeFile ? CONTEXT_SERVER_DEFAULT : CONTEXT_WHOLE_FILE);

  if (p.loading) {
    return (
      <div className={stateContainer}>
        <div className={loadingClass}>Loading diff…</div>
      </div>
    );
  }
  if (p.error) {
    return (
      <div className={stateContainer}>
        <div className={errorState}>
          <p>Failed to load changes</p>
          <p className={emptyHint}>{p.error}</p>
          {p.onRefresh && (
            <button className={errorRetryButton} onClick={p.onRefresh}>{/* analytics-exempt */}
              Retry
            </button>
          )}
        </div>
      </div>
    );
  }
  if (diff.length === 0) {
    return (
      <div className={stateContainer}>
        <div className={emptyClass}>
          <p>No changes to display</p>
          <p className={emptyHint}>Diff will show here when there are uncommitted changes.</p>
        </div>
      </div>
    );
  }

  const setMode = (m: DiffViewMode) => setPrefs.viewMode(m);
  const showSidebar = diff.length > 1 && prefs.sidebarOpen;
  const hasHunks = hunkIds.length > 0;

  return (
    <div className={css.root} ref={rootRef} data-wrap={prefs.wrap ? "true" : "false"}>
      <div className={css.toolbar}>
        <div className={css.stats}>
          {diff.length > 1 && (
            <button
              type="button"
              className={`${css.button} ${showSidebar ? css.buttonActive : ""}`}
              aria-pressed={showSidebar}
              aria-label="Toggle file sidebar"
              title="Toggle file sidebar (b)"
              onClick={() => setPrefs.sidebarOpen((o) => !o)}
              data-testid="diff-sidebar-toggle"
            >{/* analytics-exempt */}
              ☰
            </button>
          )}
          <span>
            {diff.length} {diff.length === 1 ? "file" : "files"} changed
          </span>
          <span className={css.add}>+{p.added}</span>
          <span className={css.del}>-{p.removed}</span>
        </div>
        <div className={css.toolbarGroup}>
          {(p.onPrevHunk || p.onNextHunk) && (
            <div className={css.toolbarGroup}>
              <button type="button" className={css.button} onClick={p.onPrevHunk} disabled={!hasHunks} title="Previous change (p, k)" aria-label="Previous change" data-testid="diff-prev-hunk">{/* analytics-exempt */}
                ↑ Prev
              </button>
              <span className={css.counter} data-testid="diff-hunk-counter" role="status" aria-live="polite">
                {activeHunkNumber ?? "–"}/{hunkIds.length}
              </span>
              <button type="button" className={css.button} onClick={p.onNextHunk} disabled={!hasHunks} title="Next change (n, j)" aria-label="Next change" data-testid="diff-next-hunk">{/* analytics-exempt */}
                ↓ Next
              </button>
              <span className={css.progress} data-testid="diff-difference-count">
                {hunkIds.length} {hunkIds.length === 1 ? "difference" : "differences"}
              </span>
            </div>
          )}
          {onContextLinesChange && (
            <button type="button" className={css.button} onClick={toggleWholeFile} title={wholeFile ? "Back to default context" : "Show the full file around each change"} data-testid="diff-expand-all">{/* analytics-exempt */}
              {wholeFile ? "Collapse" : "Expand all"}
            </button>
          )}
          {p.onRefresh && (
            <button type="button" className={css.button} onClick={p.onRefresh} title="Refresh diff" aria-label="Refresh diff">{/* analytics-exempt */}
              ↺
            </button>
          )}
          <div className={css.segmented} role="group" aria-label="Diff view mode">
            <button type="button" className={`${css.button} ${prefs.viewMode === "unified" ? css.buttonActive : ""}`} aria-pressed={prefs.viewMode === "unified"} onClick={() => setMode("unified")} data-testid="diff-mode-unified">{/* analytics-exempt */}
              Unified
            </button>
            <button type="button" className={`${css.button} ${prefs.viewMode === "split" ? css.buttonActive : ""}`} aria-pressed={prefs.viewMode === "split"} onClick={() => setMode("split")} title="Side-by-side (s)" data-testid="diff-mode-split">{/* analytics-exempt */}
              Split
            </button>
          </div>
          <DiffSettingsMenu
            settings={[
              { id: "wrap", label: "Wrap long lines (w)", checked: prefs.wrap, onToggle: () => setPrefs.wrap((w) => !w) },
              { id: "ignore-whitespace", label: "Ignore whitespace", checked: prefs.ignoreWhitespace, onToggle: () => setPrefs.ignoreWhitespace((v) => !v) },
              { id: "sidebar", label: "Show file sidebar (b)", checked: prefs.sidebarOpen, onToggle: () => setPrefs.sidebarOpen((o) => !o) },
              { id: "split", label: "Side-by-side view (s)", checked: prefs.viewMode === "split", onToggle: () => setMode(prefs.viewMode === "split" ? "unified" : "split") },
              ...(onContextLinesChange ? [{ id: "collapse-unchanged", label: "Collapse unchanged regions", checked: !wholeFile, onToggle: toggleWholeFile }] : []),
            ]}
          />
        </div>
      </div>

      <div className={css.body}>
        {showSidebar && (
          <DiffSidebar
            files={diff}
            width={prefs.sidebarWidth}
            onWidthChange={setPrefs.sidebarWidth}
            viewed={p.viewed}
            activeFileIndex={activeFile ?? (Number.isNaN(activeHunkFile) ? null : activeHunkFile)}
            onSelectFile={(i) => revealFile(i)}
          />
        )}
        <div className={css.content} data-testid="diff-content">
          {diff.map((file, fi) => (
            <DiffFileSection
              key={file.filename || fi}
              file={file}
              fileIndex={fi}
              context={context}
              viewMode={prefs.viewMode}
              ignoreWhitespace={prefs.ignoreWhitespace}
              collapsed={folds.get(file.filename) ?? p.viewed.has(file.filename)}
              viewed={p.viewed.has(file.filename)}
              forceRender={forced.has(fi)}
              activeHunkId={p.activeHunkId?.startsWith(`diff-hunk-${fi}-`) ? p.activeHunkId : null}
              highlighter={p.highlighter}
              languageForFile={p.languageForFile}
              onExpandContext={onContextLinesChange && !wholeFile ? expandContext : undefined}
              onExpandAll={onContextLinesChange ? expandAll : undefined}
              onToggleCollapsed={toggleCollapsed}
              onToggleViewed={toggleViewed}
              registerRef={registerRef}
            />
          ))}
        </div>
      </div>
    </div>
  );
}
