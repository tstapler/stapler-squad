"use client";

import { useMemo, useRef, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import type { LeafPane, PaneId } from "@/lib/pane/paneTypes";
import { titleFirstLine } from "@/lib/pane/paneUtils";
import { useFocusTrap } from "@/lib/hooks/useFocusTrap";
import { useTrayDismissal } from "@/lib/hooks/useTrayDismissal";
import {
  sheetBackdrop, sheet, sheetHeader, sheetSearch, sheetClose, sheetList, sheetItem, sheetRow, sheetRowTitle, sheetRowMeta, sheetEmpty,
} from "@/styles/pane/mobilePaneTabStrip.css";

interface WorkspaceSessionSwitcherProps {
  /** Every leaf of the current workspace, visible on screen or not. */
  leaves: LeafPane[];
  focusedPaneId: PaneId;
  sessions: Session[];
  onPick: (paneId: PaneId) => void;
  onClose: () => void;
}

interface Entry {
  paneId: PaneId;
  title: string;
  meta: string;
}

function toEntries(leaves: LeafPane[], sessions: Session[]): Entry[] {
  return leaves.flatMap((leaf) => {
    if (leaf.viewKind === "session-list" || !leaf.sessionId) return [];
    const session = sessions.find((s) => s.id === leaf.sessionId);
    if (!session) return [];
    const meta = [session.branch, session.program, session.category].filter(Boolean).join(" · ");
    return [{ paneId: leaf.id, title: titleFirstLine(session.title), meta }];
  });
}

/**
 * Searchable list of the sessions assigned to the current workspace. Picking one
 * focuses its pane, so it works for panes the layout does not currently show.
 */
export function WorkspaceSessionSwitcher({ leaves, focusedPaneId, sessions, onPick, onClose }: WorkspaceSessionSwitcherProps) {
  const [query, setQuery] = useState("");
  const sheetRef = useRef<HTMLDivElement>(null);
  const invokerRef = useRef<HTMLElement | null>(typeof document === "undefined" ? null : (document.activeElement as HTMLElement | null));
  const entries = useMemo(() => toEntries(leaves, sessions), [leaves, sessions]);
  const q = query.trim().toLowerCase();
  const visible = q ? entries.filter((e) => `${e.title} ${e.meta}`.toLowerCase().includes(q)) : entries;

  useTrayDismissal({ isOpen: true, isSheet: true, modal: false, trayRef: sheetRef, close: onClose });
  useFocusTrap(sheetRef, true, invokerRef);

  return (
    // analytics-exempt
    <div className={sheetBackdrop} data-testid="workspace-session-switcher" onClick={(e) => { if (e.target === e.currentTarget) onClose(); }}>
      <div ref={sheetRef} className={sheet} role="dialog" aria-modal="true" aria-label="Workspace sessions">
        <div className={sheetHeader}>
          <input
            type="search"
            className={sheetSearch}
            placeholder="Search sessions in this workspace"
            aria-label="Search sessions in this workspace"
            autoFocus
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key !== "Enter" || visible.length === 0) return;
              // Otherwise the same Enter lands in the terminal that receives focus.
              e.preventDefault();
              onPick(visible[0].paneId);
            }}
          />
          <button type="button" className={sheetClose} aria-label="Close workspace sessions" onClick={onClose}>
            {/* analytics-exempt */}
            ×
          </button>
        </div>
        {visible.length === 0 ? (
          <div className={sheetEmpty}>
            {entries.length === 0 ? "No sessions in this workspace yet" : `No sessions match “${query}”`}
          </div>
        ) : (
          <ul className={sheetList} role="listbox" aria-label="Workspace sessions">
            {visible.map((e) => (
              <li key={e.paneId} role="presentation" className={sheetItem}>
                <button
                  type="button"
                  role="option"
                  aria-selected={e.paneId === focusedPaneId}
                  className={sheetRow}
                  data-testid="workspace-session-option"
                  onClick={() => onPick(e.paneId)}
                >
                  {/* analytics-exempt */}
                  <span className={sheetRowTitle}>{e.title}</span>
                  {e.meta && <span className={sheetRowMeta}>{e.meta}</span>}
                </button>
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}
