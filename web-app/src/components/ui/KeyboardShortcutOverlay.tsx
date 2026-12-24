"use client";

import { useState, useEffect, useRef } from "react";
import { ModalFrame, ModalHeading } from "./ModalFrame";
import { registry, type ShortcutContext, type Shortcut } from "@/lib/shortcuts/shortcutRegistry";
import { Kbd } from "./Kbd";
import { FILES_CHORDS } from "@/lib/hooks/filesChords";
import { chordLabel, useLayoutMap } from "@/lib/hooks/chordLabels";
import {
  dialog,
  dialogHeader,
  dialogTitle,
  closeButton,
  searchInput,
  scrollArea,
  contextSection,
  contextHeading,
  shortcutRow,
  shortcutLabel,
  emptyMessage,
} from "./KeyboardShortcutOverlay.css";

const CONTEXT_LABELS: Record<ShortcutContext, string> = {
  global: "Global",
  "session-list": "Session List",
  approval: "Approval Review",
  terminal: "Terminal",
  cockpit: "Cockpit / Panes",
  omnibar: "Omnibar",
  diff: "Diff View",
};

interface KeyboardShortcutOverlayProps {
  isOpen: boolean;
  onClose: () => void;
}

export function KeyboardShortcutOverlay({ isOpen, onClose }: KeyboardShortcutOverlayProps) {
  const [query, setQuery] = useState("");
  const searchRef = useRef<HTMLInputElement>(null);

  // Start every open with an empty search.
  useEffect(() => {
    if (isOpen) setQuery("");
  }, [isOpen]);

  const layout = useLayoutMap();
  const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform ?? "");
  const filesRows = [
    ...FILES_CHORDS.map((c) => ({ label: c.label, ...chordLabel(c, layout, isMac) })),
    { label: "Leave the editor", text: "Esc, then Tab", note: undefined },
  ].filter((r) => !query || r.label.toLowerCase().includes(query.toLowerCase()));

  const allShortcuts = registry.getAll();
  const loweredQuery = query.toLowerCase();

  const filteredByContext: Partial<Record<ShortcutContext, Shortcut[]>> = {};
  const contexts: ShortcutContext[] = ["global", "session-list", "approval", "terminal", "cockpit", "omnibar", "diff"];

  for (const ctx of contexts) {
    const filtered = allShortcuts[ctx].filter((s) =>
      !query || s.label.toLowerCase().includes(loweredQuery)
    );
    if (filtered.length > 0) {
      filteredByContext[ctx] = filtered;
    }
  }

  const totalVisible = Object.values(filteredByContext).reduce((acc, arr) => acc + arr.length, 0) + filesRows.length;

  if (!isOpen) return null;

  return (
    <ModalFrame onClose={onClose} size="lg" focus={{ initial: searchRef }} testIds={{ panel: "keyboard-shortcuts-dialog", overlay: "keyboard-shortcuts-overlay" }}>
      <div className={dialog}>
        <div className={dialogHeader}>
          <ModalHeading className={dialogTitle}>Keyboard Shortcuts</ModalHeading>
          {// analytics-exempt
          <button className={closeButton} onClick={onClose} aria-label="Close">
            ✕
          </button>}
        </div>

        <input
          ref={searchRef}
          className={searchInput}
          type="search"
          placeholder="Search shortcuts..."
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          aria-label="Search keyboard shortcuts"
        />

        <div className={scrollArea}>
          {totalVisible === 0 ? (
            <p className={emptyMessage}>No shortcuts match &ldquo;{query}&rdquo;</p>
          ) : (
            contexts.map((ctx) => {
              const shortcuts = filteredByContext[ctx];
              if (!shortcuts || shortcuts.length === 0) return null;
              return (
                <section key={ctx} className={contextSection} aria-label={CONTEXT_LABELS[ctx]}>
                  <h3 className={contextHeading}>{CONTEXT_LABELS[ctx]}</h3>
                  {shortcuts.map((s) => (
                    <div key={s.label} className={shortcutRow}>
                      <span className={shortcutLabel}>{s.label}</span>
                      {s.key && <Kbd size="sm">
                        {[
                          s.modifiers?.meta && "⌘",
                          s.modifiers?.ctrl && "Ctrl",
                          s.modifiers?.shift && "⇧",
                          s.modifiers?.alt && "⌥",
                          s.key,
                        ]
                          .filter(Boolean)
                          .join("+")}
                      </Kbd>}
                    </div>
                  ))}
                </section>
              );
            })
          )}
          {filesRows.length > 0 && (
            <section className={contextSection} aria-label="Files">
              <h3 className={contextHeading}>Files</h3>
              {filesRows.map((r) => (
                <div key={r.label} className={shortcutRow}>
                  <span className={shortcutLabel}>{r.label}</span>
                  <Kbd size="sm">{r.text}</Kbd>
                  {r.note && <span className={shortcutLabel}>{r.note}</span>}
                </div>
              ))}
            </section>
          )}
        </div>
      </div>
    </ModalFrame>
  );
}
