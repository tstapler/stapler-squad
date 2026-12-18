"use client";

import { useEffect, useRef, type RefObject } from "react";

/**
 * Escape closes the master-detail pane (R1 V3). Focus stays on the list row that opened it, and the page's
 * `useKeyboard` ignores keys from buttons, so the pane needs its own listener; editable targets (the
 * terminal's textarea, search) keep Escape for themselves, and another dialog (help) that handled it first wins.
 * It also serves the phone modal: with focus on a button inside it `useKeyboard` ignores the key, so the
 * detail's own container (`ownerRef`) is not counted as "another dialog".
 */
export function usePaneEscape(enabled: boolean, onClose: () => void, ownerRef?: RefObject<HTMLElement | null>) {
  const onCloseRef = useRef(onClose);
  useEffect(() => { onCloseRef.current = onClose; });
  useEffect(() => {
    if (!enabled) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.defaultPrevented || e.isComposing) return;
      const target = e.target as HTMLElement | null;
      if (target?.closest("input, textarea, select, [contenteditable='true'], [role='menu']")) return;
      const dialog = target?.closest("[role='dialog']");
      if (dialog && dialog !== ownerRef?.current) return;
      onCloseRef.current();
    };
    document.addEventListener("keydown", onKeyDown);
    return () => document.removeEventListener("keydown", onKeyDown);
  }, [enabled, ownerRef]);
}
