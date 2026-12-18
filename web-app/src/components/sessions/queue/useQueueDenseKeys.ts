"use client";
// +feature: review-queue

import { useEffect, useRef } from "react";
import { claimKeyEvent } from "@/lib/shortcuts/shortcutRegistry";

interface Options {
  enabled: boolean;
  /** A modal is up (the help overlay): `[` and `]` are claimed but do nothing behind it. */
  blocked: boolean;
  onStep: (direction: 1 | -1) => void;
  onToggleHelp: () => void;
  /** Escape while the help is up: the page's own Escape handler skips a focused button, and a row is one. */
  onCloseHelp: () => void;
}

const isTypingTarget = (t: EventTarget | null) =>
  t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName) || !!t.closest(".xterm, [data-context='terminal']"));

/**
 * Dense-only window keys: `]` next, `[` previous, `?` help. Capture phase, and each handled event is claimed so
 * the cockpit shell's `[` (nav drawer) and `?` (global overlay) do not also fire on this page. Silent while a
 * field or the terminal has focus and for chords, so typing and terminal input are never intercepted.
 */
export function useQueueDenseKeys({ enabled, blocked, onStep, onToggleHelp, onCloseHelp }: Options): void {
  const latest = useRef({ blocked, onStep, onToggleHelp, onCloseHelp });
  latest.current = { blocked, onStep, onToggleHelp, onCloseHelp };
  useEffect(() => {
    if (!enabled) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && latest.current.blocked && !e.isComposing) {
        e.preventDefault();
        latest.current.onCloseHelp();
        return;
      }
      if (e.ctrlKey || e.altKey || e.metaKey || e.isComposing || e.keyCode === 229 || isTypingTarget(e.target)) return;
      if (e.key !== "]" && e.key !== "[" && e.key !== "?") return;
      claimKeyEvent(e);
      e.preventDefault();
      const { blocked: isBlocked, onStep: step, onToggleHelp: toggle } = latest.current;
      if (e.key === "?") toggle();
      else if (!isBlocked) step(e.key === "]" ? 1 : -1);
    };
    window.addEventListener("keydown", onKey, true);
    return () => window.removeEventListener("keydown", onKey, true);
  }, [enabled]);
}
