"use client";

import { useEffect, useRef, useState } from "react";
import * as css from "./RichDiff.css";

export interface DiffSetting {
  id: string;
  label: string;
  checked: boolean;
  onToggle: () => void;
}

/** Gear menu of boolean display settings (role=menuitemcheckbox); closes on Escape or outside click. */
export function DiffSettingsMenu({ settings }: { settings: DiffSetting[] }) {
  const [open, setOpen] = useState(false);
  const ref = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);

  const close = () => {
    setOpen(false);
    triggerRef.current?.focus(); // keep focus inside the diff pane so its shortcuts keep working
  };
  const items = () => Array.from(menuRef.current?.querySelectorAll<HTMLButtonElement>('[role="menuitemcheckbox"]') ?? []);
  const onMenuKeyDown = (e: React.KeyboardEvent) => {
    const list = items();
    const at = list.indexOf(document.activeElement as HTMLButtonElement);
    const move = (i: number) => {
      list[(i + list.length) % list.length]?.focus();
      e.preventDefault();
    };
    if (e.key === "ArrowDown") move(at + 1);
    else if (e.key === "ArrowUp") move(at - 1);
    else if (e.key === "Home") move(0);
    else if (e.key === "End") move(list.length - 1);
    else if (e.key === "Escape") {
      close();
      e.stopPropagation();
    } else if (e.key === "Tab") {
      triggerRef.current?.focus(); // default Tab then moves on from the trigger, not from an unmounted item
      setOpen(false);
    }
  };

  useEffect(() => {
    if (open) items()[0]?.focus();
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    document.addEventListener("mousedown", onDown);
    return () => document.removeEventListener("mousedown", onDown);
  }, [open]);

  return (
    <div className={css.menuAnchor} ref={ref}>
      <button
        ref={triggerRef}
        type="button"
        className={`${css.button} ${open ? css.buttonActive : ""}`}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label="Diff settings"
        title="Diff settings"
        onClick={() => setOpen((o) => !o)}
        data-testid="diff-settings"
      >{/* analytics-exempt */}
        ⚙
      </button>
      {open && (
        <div ref={menuRef} className={css.menu} role="menu" aria-label="Diff settings" onKeyDown={onMenuKeyDown} data-testid="diff-settings-menu">
          {settings.map((s) => (
            <button
              key={s.id}
              type="button"
              role="menuitemcheckbox"
              aria-checked={s.checked}
              tabIndex={-1}
              className={css.menuItem}
              onClick={s.onToggle}
              data-testid={`diff-setting-${s.id}`}
            >{/* analytics-exempt */}
              <span className={css.menuCheck}>{s.checked ? "✓" : ""}</span>
              {s.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
