"use client";

import { useCallback, useMemo, useRef, useState, type KeyboardEvent, type PointerEvent } from "react";
import type { DiffFile } from "@/lib/utils/parseDiff";
import { buildFileTree, type TreeNode } from "@/lib/diff/fileTree";
import { SIDEBAR_MAX, SIDEBAR_MIN, clampSidebarWidth } from "./useDiffPrefs";
import { StatusBadge } from "./DiffFileSection";
import * as css from "./RichDiff.css";

const KEY_STEP = 16;

interface DiffSidebarProps {
  files: DiffFile[];
  width: number;
  onWidthChange: (width: number) => void;
  viewed: Set<string>;
  activeFileIndex: number | null;
  onSelectFile: (index: number) => void;
}

export function DiffSidebar({ files, width, onWidthChange, viewed, activeFileIndex, onSelectFile }: DiffSidebarProps) {
  const [filter, setFilter] = useState("");
  const [closedDirs, setClosedDirs] = useState<Set<string>>(new Set());
  const tree = useMemo(() => buildFileTree(files, filter), [files, filter]);
  const viewedCount = files.filter((f) => viewed.has(f.filename)).length;

  const toggleDir = (path: string) =>
    setClosedDirs((cur) => {
      const next = new Set(cur);
      if (!next.delete(path)) next.add(path);
      return next;
    });

  const renderNode = (node: TreeNode, depth: number): React.ReactNode => {
    const indent = { paddingLeft: `${0.5 + depth * 0.9}rem` };
    if (node.kind === "dir") {
      const open = filter !== "" || !closedDirs.has(node.path);
      return (
        <div key={`d:${node.path}`}>
          <button type="button" className={css.treeRow} style={indent} onClick={() => toggleDir(node.path)} aria-expanded={open} data-testid="diff-tree-dir">{/* analytics-exempt */}
            <span aria-hidden>{open ? "▾" : "▸"}</span>
            <span className={`${css.treeName} ${css.treeDir}`} title={node.path}>{node.name}</span>
          </button>
          {open && node.children.map((c) => renderNode(c, depth + 1))}
        </div>
      );
    }
    const isViewed = viewed.has(node.path);
    return (
      <button
        key={`f:${node.path}`}
        type="button"
        className={`${css.treeRow} ${activeFileIndex === node.index ? css.treeRowActive : ""} ${isViewed ? css.treeViewed : ""}`}
        style={indent}
        onClick={() => onSelectFile(node.index)}
        title={node.path}
        aria-current={activeFileIndex === node.index ? "true" : undefined}
        data-testid="diff-tree-file"
      >{/* analytics-exempt */}
        <StatusBadge status={node.file.status} />
        <span className={css.treeName}>{node.name}</span>
        <span className={css.treeStats}>
          <span className={css.add}>+{node.file.additions}</span>
          <span className={css.del}>-{node.file.deletions}</span>
        </span>
        {isViewed && <span role="img" aria-label="Viewed">✓</span>}
      </button>
    );
  };

  return (
    <nav className={css.sidebar} style={{ width }} aria-label="Changed files" data-testid="diff-sidebar">
      <div className={css.sidebarHead}>
        <input
          type="search"
          className={css.filterInput}
          placeholder="Filter changed files"
          aria-label="Filter changed files"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          data-testid="diff-sidebar-filter"
        />
        <span className={css.progress} data-testid="diff-viewed-progress">
          {viewedCount} / {files.length} files viewed
        </span>
        <div className={css.progressBar} aria-hidden>
          <div className={css.progressFill} style={{ width: `${files.length ? (viewedCount / files.length) * 100 : 0}%` }} />
        </div>
      </div>
      <div className={css.treeScroll}>
        {tree.length === 0 ? <div className={css.noMatches} data-testid="diff-tree-empty">No files match “{filter}”</div> : tree.map((n) => renderNode(n, 0))}
      </div>
      <Resizer width={width} onWidthChange={onWidthChange} />
    </nav>
  );
}

function Resizer({ width, onWidthChange }: { width: number; onWidthChange: (w: number) => void }) {
  const drag = useRef<{ startX: number; startWidth: number } | null>(null);

  const onPointerDown = (e: PointerEvent<HTMLDivElement>) => {
    drag.current = { startX: e.clientX, startWidth: width };
    e.currentTarget.setPointerCapture?.(e.pointerId);
  };
  const onPointerMove = useCallback(
    (e: PointerEvent<HTMLDivElement>) => {
      if (drag.current) onWidthChange(clampSidebarWidth(drag.current.startWidth + e.clientX - drag.current.startX));
    },
    [onWidthChange],
  );
  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (e.key === "ArrowLeft") onWidthChange(clampSidebarWidth(width - KEY_STEP));
    else if (e.key === "ArrowRight") onWidthChange(clampSidebarWidth(width + KEY_STEP));
    else if (e.key === "Home") onWidthChange(SIDEBAR_MIN);
    else if (e.key === "End") onWidthChange(SIDEBAR_MAX);
    else return;
    e.preventDefault();
  };

  return (
    <div
      className={css.resizer}
      role="separator"
      aria-orientation="vertical"
      aria-label="Resize file sidebar"
      aria-valuenow={width}
      aria-valuemin={SIDEBAR_MIN}
      aria-valuemax={SIDEBAR_MAX}
      tabIndex={0}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={() => (drag.current = null)}
      onPointerCancel={() => (drag.current = null)}
      onKeyDown={onKeyDown}
      data-testid="diff-sidebar-resizer"
    />
  );
}
