"use client";

import { useMemo, useRef, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { titleFirstLine } from "@/lib/pane/paneUtils";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { useMediaQuery } from "@/lib/hooks/useMediaQuery";
import { usePanelHistory } from "@/lib/hooks/usePanelHistory";
import {
  sheetHeader, sheetSearch, sheetClose, sheetList, sheetItem, sheetRow, sheetRowTitle, sheetRowMeta, sheetEmpty,
} from "@/styles/pane/mobilePaneTabStrip.css";
import { pickerTitle } from "@/styles/pane/sessionPickerDialog.css";

interface SessionPickerDialogProps {
  sessions: Session[];
  /** Sessions already shown in a pane; picking one moves it here. */
  openSessionIds: ReadonlySet<string>;
  onPick: (sessionId: string) => void;
  onClose: () => void;
}

/** Searchable session chooser used to fill an empty pane. */
export function SessionPickerDialog({ sessions, openSessionIds, onPick, onClose }: SessionPickerDialogProps) {
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);
  // A bottom sheet at phone width, a centered dialog above it.
  const wide = useMediaQuery("(min-width: 601px)");

  // Hardware Back closes the picker (the sheet owns one history entry).
  usePanelHistory({ active: true, onBack: onClose });

  const q = query.trim().toLowerCase();
  const visible = useMemo(() => {
    const live = sessions.filter((s) => !s.archivedAt);
    if (!q) return live;
    return live.filter((s) => `${s.title} ${s.branch} ${s.program} ${s.category}`.toLowerCase().includes(q));
  }, [sessions, q]);

  return (
    <ModalFrame onClose={onClose} variant={wide ? "dialog" : "sheet"} size="md" focus={{ initial: searchRef }} testIds={{ panel: "session-picker-dialog", overlay: "session-picker-backdrop" }}>
        <ModalHeading className={pickerTitle}>Open a session in this pane</ModalHeading>
        <div className={sheetHeader}>
          <input
            ref={searchRef}
            type="search"
            className={sheetSearch}
            placeholder="Filter sessions"
            aria-label="Filter sessions"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter" && visible.length > 0) onPick(visible[0].id); }}
          />
          <button type="button" className={sheetClose} aria-label="Close session picker" onClick={onClose}>
            {/* analytics-exempt */}
            ×
          </button>
        </div>
        {visible.length === 0 ? (
          <div className={sheetEmpty}>{q ? `No sessions match “${query}”` : "No sessions yet"}</div>
        ) : (
          <ul className={sheetList} aria-label="Sessions">
            {visible.map((s) => {
              const meta = [s.branch, s.program, s.category].filter(Boolean).join(" · ");
              const open = openSessionIds.has(s.id);
              return (
                <li key={s.id} className={sheetItem}>
                  <button type="button" className={sheetRow} onClick={() => onPick(s.id)}>
                    {/* analytics-exempt */}
                    <span className={sheetRowTitle}>{titleFirstLine(s.title)}</span>
                    {(meta || open) && (
                      <span className={sheetRowMeta}>{[meta, open ? "open in another pane — will move here" : ""].filter(Boolean).join(" · ")}</span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
    </ModalFrame>
  );
}
