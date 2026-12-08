"use client";

import { Fragment, memo, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import type { DiffFile, DiffHunk, DiffLine } from "@/lib/utils/parseDiff";
import type { Highlighter } from "@/lib/highlight/types";
import { hunkDomId, pairSplitRows } from "@/lib/diff/diffNavigation";
import { annotateHunk, hiddenLinesAbove, mayHaveLinesBelow, renderedLineCount, type LineAnnotation } from "@/lib/diff/annotateHunk";
import { lineSpans, tokenizeHunk, type HunkTokens } from "@/lib/diff/hunkTokens";
import { segmentLine } from "@/lib/diff/lineSegments";
import { syntaxScope } from "@/components/shared/DiffRenderer.css";
import type { DiffHighlightProps, DiffViewMode } from "@/components/shared/DiffRenderer";
import * as css from "./RichDiff.css";

/** Lines revealed per expand click. */
export const EXPAND_STEP = 10;
/** Files that would put more lines than this on screen render only on request. */
export const LARGE_FILE_LINES = 3000;
const ESTIMATED_LINE_PX = 21;
const TOKEN_BATCH = 8;
const EMPTY_TOKENS = new Map<number, HunkTokens>();

const STATUS_BADGE = {
  added: { letter: "A", cls: css.statusAdded, label: "Added" },
  modified: { letter: "M", cls: css.statusModified, label: "Modified" },
  deleted: { letter: "D", cls: css.statusDeleted, label: "Deleted" },
  renamed: { letter: "R", cls: css.statusRenamed, label: "Renamed" },
} as const;

export function StatusBadge({ status }: { status: DiffFile["status"] }) {
  const b = STATUS_BADGE[status];
  return (
    <span className={`${css.statusBadge} ${b.cls}`} title={b.label} role="img" aria-label={b.label} data-testid={`diff-status-${status}`}>
      {b.letter}
    </span>
  );
}

/** Tokenizes a file's hunks lazily, only while `active`; publishes in batches to avoid per-hunk re-renders. */
function useFileTokens(file: DiffFile, active: boolean, highlighter?: Highlighter, languageForFile?: (f: string) => string) {
  // Tokens are offsets into one parse of the file; keyed by `file` so new content never sees old spans.
  const [state, setState] = useState<{ file: DiffFile; map: Map<number, HunkTokens> }>({ file, map: EMPTY_TOKENS });
  const tokens = state.file === file ? state.map : EMPTY_TOKENS;
  useEffect(() => {
    if (!active || !highlighter || !languageForFile) return;
    let cancelled = false;
    const acc = new Map<number, HunkTokens>();
    const language = languageForFile(file.filename);
    (async () => {
      let unpublished = 0;
      for (let hi = 0; hi < file.changes.length && !cancelled; hi++) {
        const t = await tokenizeHunk(file.changes[hi].lines, language, highlighter);
        if (cancelled) return;
        if (t) {
          acc.set(hi, t);
          if (++unpublished >= TOKEN_BATCH) {
            unpublished = 0;
            setState({ file, map: new Map(acc) });
          }
        }
        await new Promise((resolve) => setTimeout(resolve, 0));
      }
      if (!cancelled) setState({ file, map: new Map(acc) });
    })();
    return () => {
      cancelled = true;
    };
  }, [file, active, highlighter, languageForFile]);
  return tokens;
}

interface LineProps {
  line: DiffLine;
  annotation: LineAnnotation;
  tokens: HunkTokens | undefined;
  lineIndex: number;
}

/** One line's text, cut at syntax-token and intra-line-change boundaries. */
function LineText({ line, annotation, tokens, lineIndex }: LineProps): ReactNode {
  const text = line.content.slice(1);
  const segments = segmentLine(text, lineSpans(tokens, lineIndex), annotation.ranges);
  if (segments.length === 0) return text;
  const changedCls = line.type === "add" ? css.changedAdd : css.changedDel;
  return segments.map((s, i) => (
    <span
      key={i}
      className={`${s.className ?? ""} ${s.changed ? changedCls : ""}`.trim() || undefined}
      data-token={s.className?.replace("ssq-tok-", "")}
      data-intraline={s.changed ? "true" : undefined}
    >
      {s.text}
    </span>
  ));
}

const MARKER: Record<DiffLine["type"], string> = { add: "+", delete: "-", context: " " };

const cellTint =(type: DiffLine["type"] | null, ws: boolean) =>
  type === null ? css.emptyCell : ws || type === "context" ? "" : type === "add" ? css.addCell : css.delCell;

const UnifiedRows = memo(function UnifiedRows({ hunk, ann, tokens }: { hunk: DiffHunk; ann: LineAnnotation[]; tokens?: HunkTokens }) {
  return (
    <>
      {hunk.lines.map((l, li) => {
        const tint = cellTint(l.type, ann[li].whitespaceOnly);
        return (
          <div key={li} className={css.row} data-testid="diff-line">
            <span className={`${css.num} ${tint}`}>{l.oldLineNumber ?? ""}</span>
            <span className={`${css.num} ${tint}`}>{l.newLineNumber ?? ""}</span>
            <span className={`${css.marker} ${tint}`}>{MARKER[l.type].trim()}</span>
            <span className={`${css.code} ${tint}`}>
              <LineText line={l} annotation={ann[li]} tokens={tokens} lineIndex={li} />
            </span>
          </div>
        );
      })}
    </>
  );
});

const SplitRows = memo(function SplitRows({ hunk, ann, tokens }: { hunk: DiffHunk; ann: LineAnnotation[]; tokens?: HunkTokens }) {
  return (
    <>
      {pairSplitRows(hunk.lines).map((r, ri) => {
        const side = (l: DiffLine | null, idx: number, which: "left" | "right") => {
          const tint = cellTint(l?.type ?? null, l ? ann[idx].whitespaceOnly : false);
          return (
            <span
              className={`${css.code} ${css.splitCode} ${tint}`}
              data-side={which}
              data-testid={l ? undefined : "diff-split-placeholder"}
            >
              {l && <span className={css.splitMarker}>{MARKER[l.type]}</span>}
              {l && <LineText line={l} annotation={ann[idx]} tokens={tokens} lineIndex={idx} />}
            </span>
          );
        };
        const numTint = (l: DiffLine | null, idx: number) => cellTint(l?.type ?? null, l ? ann[idx].whitespaceOnly : false);
        return (
          <div key={ri} className={css.row} data-testid="diff-line">
            {side(r.left, r.leftIdx, "left")}
            <span className={`${css.num} ${css.gutterBorder} ${numTint(r.left, r.leftIdx)}`}>{r.left?.oldLineNumber ?? ""}</span>
            <span className={`${css.num} ${css.gutterBorder} ${numTint(r.right, r.rightIdx)}`}>{r.right?.newLineNumber ?? ""}</span>
            {side(r.right, r.rightIdx, "right")}
          </div>
        );
      })}
    </>
  );
});

/** Context is one setting for the whole diff, so every gap grows together; the label says so. */
const stepLabel = (step: number, side: "above" | "below") =>
  `Show ${step} more ${step === 1 ? "line" : "lines"} ${side} (all changes)`;

function ExpandRow({ direction, hidden, onExpand, onExpandAll }: {
  direction: "above" | "below" | "between";
  hidden?: number;
  onExpand: () => void;
  onExpandAll?: () => void;
}) {
  const step = hidden === undefined ? EXPAND_STEP : Math.min(hidden, EXPAND_STEP);
  return (
    <div className={css.gapRow} data-testid={`diff-gap-${direction}`}>
      {direction !== "below" && (
        <button type="button" className={css.gapButton} onClick={onExpand} data-testid="diff-expand-above" aria-label={stepLabel(step, "above")}>{/* analytics-exempt */}
          ▲ {stepLabel(step, "above")}
        </button>
      )}
      {hidden !== undefined && hidden > EXPAND_STEP && onExpandAll && (
        <button type="button" className={css.gapButton} onClick={onExpandAll} data-testid="diff-expand-hidden">{/* analytics-exempt */}
          Expand all files in full ({hidden} hidden lines here)
        </button>
      )}
      {direction !== "above" && (
        <button type="button" className={css.gapButton} onClick={onExpand} data-testid="diff-expand-below" aria-label={stepLabel(step, "below")}>{/* analytics-exempt */}
          ▼ {stepLabel(step, "below")}
        </button>
      )}
    </div>
  );
}

interface DiffFileCallbacks {
  onToggleCollapsed: (path: string) => void;
  onToggleViewed: (path: string) => void;
  registerRef: (index: number, el: HTMLDivElement | null) => void;
}

export interface DiffFileSectionProps extends DiffHighlightProps, DiffFileCallbacks {
  file: DiffFile;
  fileIndex: number;
  viewMode: DiffViewMode;
  ignoreWhitespace: boolean;
  collapsed: boolean;
  viewed: boolean;
  /** Context lines the whole diff was produced with (see `shownContext`). */
  context: number;
  /** Render now even if off-screen (navigation targets). */
  forceRender: boolean;
  activeHunkId: string | null;
  /** Present when the user can ask for more context; absent hides the expand rows. */
  onExpandContext?: () => void;
  onExpandAll?: () => void;
}

function estimateHeight(file: DiffFile): number {
  return file.changes.reduce((n, h) => n + h.lines.length + 1, 1) * ESTIMATED_LINE_PX;
}

export const DiffFileSection = memo(function DiffFileSection(p: DiffFileSectionProps) {
  const { file, fileIndex } = p;
  const hostRef = useRef<HTMLDivElement>(null);
  const [seen, setSeen] = useState(typeof IntersectionObserver === "undefined");
  const [showLarge, setShowLarge] = useState(false);
  // Next/Prev landing here is a request to see the file, and it stays rendered afterwards.
  const reached = p.activeHunkId !== null;
  useEffect(() => {
    if (reached) setShowLarge(true);
  }, [reached]);
  const lineCount = renderedLineCount(file);
  const deferred = lineCount > LARGE_FILE_LINES && !showLarge && !reached;
  const hasHunks = file.changes.length > 0;
  const visible = seen || p.forceRender || reached;
  const renderBody = !p.collapsed && visible && hasHunks && !deferred;
  // Asking for more context from this file keeps it on screen even if that makes it large.
  const keepOpen = (expand?: () => void) =>
    expand &&
    (() => {
      setShowLarge(true);
      expand();
    });
  const onExpandContext = keepOpen(p.onExpandContext);
  const onExpandAll = keepOpen(p.onExpandAll);
  const toggleRef = useRef<HTMLButtonElement>(null);
  const showLargeDiff = () => {
    setShowLarge(true);
    // The clicked button goes away; keep focus in the pane so its shortcuts keep working.
    toggleRef.current?.focus({ preventScroll: true });
  };

  useEffect(() => {
    if (seen || !hostRef.current) return;
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && setSeen(true), { rootMargin: "800px 0px" });
    io.observe(hostRef.current);
    return () => io.disconnect();
  }, [seen]);

  const tokens = useFileTokens(file, renderBody, p.highlighter, p.languageForFile);
  const annotations = useMemo(
    () => (renderBody ? file.changes.map((h) => annotateHunk(h, p.ignoreWhitespace)) : []),
    [renderBody, file, p.ignoreWhitespace],
  );

  const placeholder = (text: string, action?: ReactNode) => (
    <div className={css.placeholder} data-testid="diff-file-placeholder">
      {text}
      {action}
    </div>
  );

  let body: ReactNode = null;
  if (p.collapsed) body = null;
  else if (file.binary) body = placeholder("Binary file not shown");
  else if (!hasHunks) {
    body = placeholder(
      file.status === "renamed"
        ? `Renamed${file.similarity !== undefined ? ` (${file.similarity}% similar)` : ""} with no content changes`
        : "No textual changes",
    );
  } else if (deferred) {
    body = placeholder(
      `Large diff (${lineCount} lines) not rendered`,
      <button type="button" className={css.button} onClick={showLargeDiff} data-testid="diff-show-large">{/* analytics-exempt */}
        Show diff
      </button>,
    );
  } else if (!visible) {
    body = <div style={{ minHeight: estimateHeight(file) }} data-testid="diff-file-pending" />;
  } else {
    body = (
      <div className={`${p.viewMode === "split" ? css.splitGrid : css.unifiedGrid} ${syntaxScope}`} data-testid={p.viewMode === "split" ? "diff-split-grid" : "diff-unified-grid"}>
        {file.changes.map((h, hi) => {
          const id = hunkDomId(fileIndex, hi);
          const above = onExpandContext ? hiddenLinesAbove(file, hi) : 0;
          const canExpandBelow = hi === file.changes.length - 1 && mayHaveLinesBelow(file, p.context);
          const Rows = p.viewMode === "split" ? SplitRows : UnifiedRows;
          return (
            <Fragment key={hi}>
              {above > 0 && onExpandContext && (
                <ExpandRow direction={hi === 0 ? "above" : "between"} hidden={above} onExpand={onExpandContext} onExpandAll={onExpandAll} />
              )}
              <div className={css.hunkHeader} data-hunk-id={id} data-testid={id} data-active={p.activeHunkId === id ? "true" : undefined}>
                @@ -{h.oldStart},{h.oldLines} +{h.newStart},{h.newLines} @@
              </div>
              <Rows hunk={h} ann={annotations[hi] ?? []} tokens={tokens.get(hi)} />
              {canExpandBelow && onExpandContext && <ExpandRow direction="below" onExpand={onExpandContext} />}
            </Fragment>
          );
        })}
      </div>
    );
  }

  return (
    <div ref={(el) => { hostRef.current = el; p.registerRef(fileIndex, el); }} className={css.fileSection} data-testid="diff-file" data-file={file.filename}>
      <div className={css.fileHeader}>
        <button
          ref={toggleRef}
          type="button"
          className={css.button}
          onClick={() => p.onToggleCollapsed(file.filename)}
          aria-expanded={!p.collapsed}
          aria-label={`${p.collapsed ? "Expand" : "Collapse"} ${file.filename}`}
          data-testid="diff-file-toggle"
        >{/* analytics-exempt */}
          {p.collapsed ? "▸" : "▾"}
        </button>
        <StatusBadge status={file.status} />
        <span className={css.fileTitle} title={file.filename}>
          {file.oldFilename && file.status === "renamed" && <span className={css.renamedFrom}>{file.oldFilename} → </span>}
          {file.filename}
        </span>
        <span className={css.add}>+{file.additions}</span>
        <span className={css.del}>-{file.deletions}</span>
        <label className={css.viewedLabel}>
          <input type="checkbox" checked={p.viewed} onChange={() => p.onToggleViewed(file.filename)} aria-label={`Viewed ${file.filename}`} data-shortcuts="keep" data-testid="diff-file-viewed" />
          Viewed
        </label>
      </div>
      {body}
    </div>
  );
});
