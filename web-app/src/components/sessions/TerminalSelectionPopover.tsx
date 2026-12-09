"use client";

import { useLayoutEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { copyToClipboard } from "@/lib/clipboard";
import { extractHttpUrls, parseSafeHttpUrl } from "@/lib/terminal/selectionLinks";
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

/**
 * Copy / Copy link / Open link for the current terminal selection. Renders only while `owner` holds
 * the global popover claim (lib/terminal/selectionPopoverStore), so there is never more than one.
 * Actions run on pointerdown (iOS only allows clipboard writes in a synchronous gesture) and on
 * click (keyboard activation); pointerdown is default-prevented so the terminal keeps focus.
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

  const link = extractHttpUrls(anchor.text)[0];
  const run = (action: () => void) => {
    action();
    owner.hide();
  };
  const button = (label: string, text: string, action: () => void) => (
    <button
      type="button"
      aria-label={label}
      className={styles.floatingCopyButton}
      onPointerDown={(e) => {
        e.preventDefault();
        if (!(e.button > 0)) run(action); // ignore right/middle clicks
      }}
      onClick={() => run(action)}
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
      aria-label="Selection actions"
      data-testid="terminal-selection-popover"
      className={styles.selectionPopover}
      style={{ left: anchor.left, top: anchor.top }}
    >
      {link && button("Open link", "Open link", () => openHttpUrl(link))}
      {link && button("Copy link", "Copy link", () => void copyToClipboard(link).then(onCopyResult))}
      {button("Copy selected text", "Copy", onCopySelection)}
    </div>,
    document.body,
  );
}
