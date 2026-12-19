"use client";

import { useEffect, useId, useMemo, useRef, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import type { LeafPane, PaneId } from "@/lib/pane/paneTypes";
import { titleFirstLine } from "@/lib/pane/paneUtils";
import { ModalFrame } from "@/components/ui/ModalFrame";
import { usePanelHistory } from "@/lib/hooks/usePanelHistory";
import { visuallyHidden } from "@/styles/a11y.css";
import {
  sheetHeader, sheetSearch, sheetClose, sheetList, sheetItem, sheetRow, sheetRowTitle, sheetRowMeta, sheetEmpty,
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
  const [activeIndex, setActiveIndex] = useState(0);
  const baseId = useId();
  const searchRef = useRef<HTMLInputElement>(null);
  // A pick focuses the picked pane's terminal after this closes; restoring focus to the opener would undo that.
  const pickedRef = useRef(false);
  const pick = (paneId: PaneId) => {
    pickedRef.current = !window.matchMedia?.("(pointer: coarse)").matches;
    onPick(paneId);
  };
  const entries = useMemo(() => toEntries(leaves, sessions), [leaves, sessions]);
  const q = query.trim().toLowerCase();
  const visible = q ? entries.filter((e) => `${e.title} ${e.meta}`.toLowerCase().includes(q)) : entries;

  const active = Math.min(activeIndex, Math.max(visible.length - 1, 0));
  const optionId = (i: number) => `${baseId}-opt-${i}`;

  useEffect(() => {
    // Optional call: jsdom has no scrollIntoView.
    document.getElementById(`${baseId}-opt-${active}`)?.scrollIntoView?.({ block: "nearest" });
  }, [active, baseId, visible.length]);

  const onSearchKeyDown = (e: React.KeyboardEvent) => {
    // The always-visible list marks this combobox expanded, so ModalFrame leaves Escape to it; it has no popup to close first.
    if (e.key === "Escape") {
      e.preventDefault();
      onClose();
      return;
    }
    // Safari fires the committing Enter after compositionend with isComposing false and keyCode 229.
    if (visible.length === 0 || e.nativeEvent.isComposing || e.keyCode === 229) return;
    const move = (to: number) => { e.preventDefault(); setActiveIndex(to); };
    if (e.key === "ArrowDown") move((active + 1) % visible.length);
    else if (e.key === "ArrowUp") move((active - 1 + visible.length) % visible.length);
    // Home/End stay with the text caret in the search input.
    else if (e.key === "Enter") {
      // Otherwise the same Enter lands in the terminal that receives focus.
      e.preventDefault();
      pick(visible[active].paneId);
    }
  };

  // Hardware Back closes the switcher (it owns one history entry while open).
  usePanelHistory({ active: true, onBack: onClose });

  return (
    <ModalFrame onClose={onClose} variant="sheet" label="Workspace sessions" focus={{ initial: searchRef, skipRestore: pickedRef }} testIds={{ panel: "workspace-session-switcher", overlay: "workspace-session-switcher-backdrop" }}>
        <div className={sheetHeader}>
          <input
            ref={searchRef}
            type="search"
            role="combobox"
            aria-expanded={visible.length > 0}
            aria-autocomplete="list"
            className={sheetSearch}
            placeholder="Search sessions in this workspace"
            aria-label="Search sessions in this workspace"
            value={query}
            aria-controls={`${baseId}-list`}
            aria-activedescendant={visible.length > 0 ? optionId(active) : undefined}
            aria-describedby={`${baseId}-hint`}
            onChange={(e) => { setQuery(e.target.value); setActiveIndex(0); }}
            onKeyDown={onSearchKeyDown}
          />
          <button type="button" className={sheetClose} aria-label="Close workspace sessions" onClick={onClose}>
            {/* analytics-exempt */}
            ×
          </button>
        </div>
        <div id={`${baseId}-hint`} className={sheetEmpty}>
          Up and Down arrow keys to move, Enter to open the highlighted session, Esc to close
        </div>
        {visible.length === 0 ? (
          <div className={sheetEmpty}>
            {entries.length === 0 ? "No sessions in this workspace yet" : `No sessions match “${query}”`}
          </div>
        ) : (
          <ul id={`${baseId}-list`} className={sheetList} role="listbox" aria-label="Workspace sessions">
            {visible.map((e, i) => (
              <li key={e.paneId} role="presentation" className={sheetItem}>
                {/* A div, not a button: options are driven by aria-activedescendant from the search input,
                    and a focusable-selector match would break the focus trap's first/last detection. */}
                <div
                  role="option"
                  id={optionId(i)}
                  aria-selected={i === active}
                  data-current-pane={e.paneId === focusedPaneId ? "true" : undefined}
                  className={sheetRow}
                  data-testid="workspace-session-option"
                  onClick={() => pick(e.paneId)}
                >
                  {/* analytics-exempt */}
                  <span className={sheetRowTitle}>{e.title}</span>
                  {e.meta && <span className={sheetRowMeta}>{e.meta}</span>}
                  {e.paneId === focusedPaneId && <span className={visuallyHidden}>, current pane</span>}
                </div>
              </li>
            ))}
          </ul>
        )}
    </ModalFrame>
  );
}
