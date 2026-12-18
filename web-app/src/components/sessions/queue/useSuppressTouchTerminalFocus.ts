"use client";

import { useEffect, type RefObject } from "react";

const TAP_WINDOW_MS = 1000;

/**
 * Stops a terminal from taking focus (and raising the soft keyboard) when it was not tapped. The terminal
 * focuses itself whenever it becomes visible, which on a phone pops the keyboard on every queue advance;
 * a tap inside the terminal within a second still focuses it.
 */
export function useSuppressTouchTerminalFocus(containerRef: RefObject<HTMLElement | null>, enabled: boolean): void {
  useEffect(() => {
    const root = containerRef.current;
    if (!enabled || !root) return;
    let lastTap = -Infinity;
    const inTerminal = (t: EventTarget | null) => t instanceof Element && !!t.closest(".xterm");
    const onPointer = (e: Event) => { if (inTerminal(e.target)) lastTap = performance.now(); };
    const onFocus = (e: FocusEvent) => {
      const t = e.target;
      if (!(t instanceof HTMLElement) || t.tagName !== "TEXTAREA" || !inTerminal(t)) return;
      if (performance.now() - lastTap > TAP_WINDOW_MS) t.blur();
    };
    root.addEventListener("pointerdown", onPointer, true);
    root.addEventListener("touchstart", onPointer, true);
    root.addEventListener("focusin", onFocus, true);
    return () => {
      root.removeEventListener("pointerdown", onPointer, true);
      root.removeEventListener("touchstart", onPointer, true);
      root.removeEventListener("focusin", onFocus, true);
    };
  }, [containerRef, enabled]);
}
