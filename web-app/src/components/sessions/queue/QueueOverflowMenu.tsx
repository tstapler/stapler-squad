"use client";
// +feature: review-queue

import { useEffect, useId, useRef, useState } from "react";
import * as styles from "./QueueChrome.css";

export interface QueueMenuEntry {
  id: string;
  label: string;
  /** Present for a toggle: rendered as a menuitemcheckbox. */
  checked?: boolean;
  disabled?: boolean;
  testId?: string;
  onSelect: () => void;
}

/** The strip's overflow ("More actions") menu: a 44 px trigger, Escape/outside-click close, focus back to the trigger. */
export function QueueOverflowMenu({ entries }: { entries: QueueMenuEntry[] }) {
  const [open, setOpen] = useState(false);
  const anchor = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const menuId = useId();

  useEffect(() => {
    if (!open) return;
    anchor.current?.querySelector<HTMLElement>('[role^="menuitem"]')?.focus();
    const away = (e: PointerEvent) => { if (!anchor.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);

  const close = () => { setOpen(false); trigger.current?.focus(); };
  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") { e.stopPropagation(); close(); return; }
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    const items = [...(anchor.current?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])];
    const at = items.indexOf(document.activeElement as HTMLElement);
    items[(at + (e.key === "ArrowDown" ? 1 : -1) + items.length) % items.length]?.focus();
  };

  return (
    <div className={styles.menuAnchor} ref={anchor} onKeyDown={open ? onKeyDown : undefined}
      onBlur={(e) => { if (open && !anchor.current?.contains(e.relatedTarget as Node | null)) setOpen(false); }}>
      <button type="button" ref={trigger} className={styles.touchButton} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? menuId : undefined} aria-label="More actions"
        onClick={() => setOpen((v) => !v)} data-testid="queue-strip-more">{/* analytics-exempt */}&#8943;</button>
      {open && (
        <div className={styles.menu} id={menuId} role="menu" aria-label="More actions" data-testid="queue-strip-menu">
          {entries.map((e) => (
            <button key={e.id} type="button" role={e.checked === undefined ? "menuitem" : "menuitemcheckbox"} aria-checked={e.checked}
              aria-disabled={e.disabled || undefined} className={styles.menuItem} data-testid={e.testId}
              onClick={() => { if (e.disabled) return; e.onSelect(); if (e.checked === undefined) close(); }}>{/* analytics-exempt */}
              <span>{e.label}</span>
              {e.checked !== undefined && <span aria-hidden="true">{e.checked ? "On" : "Off"}</span>}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
