"use client";

import { useEffect, type RefObject } from "react";

const TAP_WINDOW_MS = 1000;

/**
 * Stops a terminal from taking focus (touch: the soft keyboard; desktop pane: the list's shortcuts) when it was not clicked. The terminal
 * focuses itself whenever it becomes visible, which on a phone pops the keyboard on every queue advance;
 * a tap inside the terminal within a second still focuses it.
 */
export function useSuppressTouchTerminalFocus(containerRef: RefObject<HTMLElement | null>, enabled: boolean): void {
  useEffect(() => {
    const root = containerRef.current;
    if (!enabled || !root) return;
    let lastTap = -Infinity;
    const inTerminal = (t: EventTarget | null) => t instanceof Element && !!t.closest(".xterm");
    const intent = (t: EventTarget | null) => inTerminal(t) || (t instanceof Element && !!t.closest('[data-testid="queue-open-terminal"]'));
    const onPointer = (e: Event) => { if (intent(e.target)) lastTap = performance.now(); };
    // Keyboard users tabbing into the terminal are not a touch accident.
    const onKey = () => { lastTap = performance.now(); };
    const onFocus = (e: FocusEvent) => {
      const t = e.target;
      if (!(t instanceof HTMLElement) || t.tagName !== "TEXTAREA" || !inTerminal(t)) return;
      if (performance.now() - lastTap <= TAP_WINDOW_MS) return;
      t.blur();
      // The row that opened the detail keeps focus, so ] [ ? and Escape still reach the queue.
      if (e.relatedTarget instanceof HTMLElement && e.relatedTarget.isConnected) e.relatedTarget.focus();
    };
    root.addEventListener("pointerdown", onPointer, true);
    root.addEventListener("touchstart", onPointer, true);
    root.addEventListener("keydown", onKey, true);
    root.addEventListener("focusin", onFocus, true);
    return () => {
      root.removeEventListener("pointerdown", onPointer, true);
      root.removeEventListener("touchstart", onPointer, true);
      root.removeEventListener("keydown", onKey, true);
      root.removeEventListener("focusin", onFocus, true);
    };
  }, [containerRef, enabled]);
}
