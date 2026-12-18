"use client";

import { useEffect } from "react";

/**
 * Escape closes the master-detail pane (R1 V3). Focus stays on the list row that opened it, and the page's
 * `useKeyboard` ignores keys from buttons, so the pane needs its own listener; editable targets (the
 * terminal's textarea, search) keep Escape for themselves, and a dialog that handled it first wins.
 */
export function usePaneEscape(enabled: boolean, onClose: () => void) {
  useEffect(() => {
    if (!enabled) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      if (target?.closest("input, textarea, select, [contenteditable='true'], [role='dialog'], [role='menu']")) return;
      onClose();
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [enabled, onClose]);
}
