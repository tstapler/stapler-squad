"use client";

import { useLayoutEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { copyToClipboard } from "@/lib/clipboard";
import { parseSafeHttpUrl, wholeSelectionUrl } from "@/lib/terminal/selectionLinks";
import { POPOVER_ATTR, useOwnedAnchor, type PopoverOwner } from "@/lib/terminal/selectionPopoverStore";
import * as styles from "./XtermTerminal.css";

interface Props {
  owner: PopoverOwner;
  /** Copies the terminal's current selection (the shared clipboard contract). */
  onCopySelection: () => void;
  /** Reports the outcome of a link copy the same way every other copy path does. */
  onCopyResult: (ok: boolean) => void;
}

function openHttpUrl(url: string) {
  const parsed = parseSafeHttpUrl(url);
  if (parsed) window.open(parsed.href, "_blank", "noopener,noreferrer");
}

function moveFocusWithArrows(e: React.KeyboardEvent<HTMLDivElement>) {
  const buttons = Array.from(e.currentTarget.querySelectorAll<HTMLElement>("button"));
  const at = buttons.indexOf(document.activeElement as HTMLElement);
  if (at < 0) return;
  const next = { ArrowRight: at + 1, ArrowLeft: at - 1, Home: 0, End: buttons.length - 1 }[e.key];
  if (next === undefined) return;
  e.preventDefault();
  buttons[(next + buttons.length) % buttons.length].focus();
}

/**
 * Copy / Copy link / Open link for the current terminal selection. Renders only while `owner` holds
 * the global popover claim (lib/terminal/selectionPopoverStore), so there is never more than one.
 * Copy actions run on pointerdown (iOS only allows clipboard writes in a synchronous gesture) and on
 * keyboard click; Open link runs on click only (touch pointerdown is not a gesture for window.open).
 * Pointerdown is default-prevented so the terminal keeps focus; F6 moves focus into the toolbar.
 */
export function TerminalSelectionPopover({ owner, onCopySelection, onCopyResult }: Props) {
  const anchor = useOwnedAnchor(owner);
  const ref = useRef<HTMLDivElement>(null);
  // Select-all anchors at the buffer's end (bottom-right), which can sit past the viewport edge.
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || !anchor) return;
    const { width, height } = el.getBoundingClientRect();
    el.style.left = `${Math.max(4, Math.min(anchor.left, window.innerWidth - width - 4))}px`;
    el.style.top = `${Math.max(4, Math.min(anchor.top, window.innerHeight - height - 4))}px`;
  }, [anchor]);
  if (!anchor || typeof document === "undefined") return null;

  const link = wholeSelectionUrl(anchor.text);
  const run = (action: () => void) => {
    action();
    owner.hide();
  };
  // clickOnly: window.open is only a user gesture on click for touch, so it must not run on pointerdown.
  const button = (label: string, text: string, action: () => void, clickOnly = false) => (
    <button
      type="button"
      aria-label={label}
      className={styles.floatingCopyButton}
      onPointerDown={(e) => {
        e.preventDefault();
        if (!clickOnly && !(e.button > 0)) run(action); // ignore right/middle clicks
      }}
      // detail > 0 is a pointer click already handled on pointerdown; detail 0 is keyboard/assistive activation.
      onClick={(e) => (clickOnly || e.detail === 0) && run(action)}
    >
      {/* analytics-exempt */}
      {text}
    </button>
  );

  return createPortal(
    <div
      ref={ref}
      {...{ [POPOVER_ATTR]: "" }}
      role="toolbar"
      onKeyDown={moveFocusWithArrows}
      aria-label="Selection actions"
      data-testid="terminal-selection-popover"
      className={styles.selectionPopover}
      style={{ left: anchor.left, top: anchor.top }}
    >
      {link && button("Open link", "Open link", () => openHttpUrl(link), true)}
      {link && button("Copy link", "Copy link", () => void copyToClipboard(link).then(onCopyResult))}
      {button("Copy selected text", "Copy", onCopySelection)}
    </div>,
    document.body,
  );
}
