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

  useEffect(() => {
    if (!open) return;
    const onDown = (e: MouseEvent) => !ref.current?.contains(e.target as Node) && setOpen(false);
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setOpen(false);
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [open]);

  return (
    <div className={css.menuAnchor} ref={ref}>
      <button
        type="button"
        className={`${css.button} ${open ? css.buttonActive : ""}`}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-label="Diff settings"
        title="Diff settings"
        onClick={() => setOpen((o) => !o)}
        data-testid="diff-settings"
      >
        ⚙
      </button>
      {open && (
        <div className={css.menu} role="menu" aria-label="Diff settings" data-testid="diff-settings-menu">
          {settings.map((s) => (
            <button
              key={s.id}
              type="button"
              role="menuitemcheckbox"
              aria-checked={s.checked}
              className={css.menuItem}
              onClick={s.onToggle}
              data-testid={`diff-setting-${s.id}`}
            >
              <span className={css.menuCheck}>{s.checked ? "✓" : ""}</span>
              {s.label}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
