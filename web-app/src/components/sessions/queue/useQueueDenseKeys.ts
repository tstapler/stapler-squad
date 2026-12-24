"use client";
// +feature: review-queue

import { useEffect, useRef } from "react";
import { claimKeyEvent } from "@/lib/shortcuts/shortcutRegistry";
import { getSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";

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
  t instanceof HTMLElement && (t.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(t.tagName) || !!t.closest(".xterm, [data-context='terminal'], [contenteditable]:not([contenteditable=false])"));

const QUEUE_OWNED = "[data-queue-owned]"; // the detail modal, or the content of the help dialog; dialogs nested in them still block
const NON_BLOCKING = '[data-testid="notification-tray"]'; // CommandBar's rule: the tray is non-modal and never blocks keys

const isVisible = (el: HTMLElement) =>
  !el.hidden && el.getAttribute("data-state") !== "closed" && !el.closest('[aria-hidden="true"], [inert]') &&
  (typeof el.checkVisibility === "function" ? el.checkVisibility() : true);

/** A modal, an open menu or the command bar is up anywhere (same visibility rules as CommandBar's leader guard). */
function foreignOverlayOpen(target: EventTarget | null): boolean {
  if (target instanceof HTMLElement && target.closest("[role=menu], [role=listbox], [role=menuitem]")) return true;
  if (document.querySelector('[aria-haspopup]:not([aria-haspopup="false"])[aria-expanded="true"]')) return true;
  const overlays = document.querySelectorAll<HTMLElement>("[role=dialog], [role=alertdialog], [role=menu]");
  return Array.from(overlays).some((d) => !d.matches(QUEUE_OWNED) && !d.querySelector(`:scope > ${QUEUE_OWNED}`) && !d.matches(NON_BLOCKING) && isVisible(d));
}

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
      if (!getSingleCharEnabled() || foreignOverlayOpen(e.target)) return;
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
