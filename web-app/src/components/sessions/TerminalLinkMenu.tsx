"use client";

import { useEffect, useLayoutEffect, useRef } from "react";
import { createPortal } from "react-dom";
import * as styles from "./TerminalContextMenu.css";

const VIEWPORT_SETTLE_MS = 700;
const SCROLL_DISMISS_PX = 24;
const EDGE_PX = 8;

/** Top-left for a menu of the given size so it stays inside the visual viewport (layout viewport when unavailable). */
export function clampToViewport(
  x: number,
  y: number,
  width: number,
  height: number,
  vv: Pick<VisualViewport, "offsetLeft" | "offsetTop" | "width" | "height"> | null,
): { left: number; top: number } {
  const minLeft = (vv?.offsetLeft ?? 0) + EDGE_PX;
  const minTop = (vv?.offsetTop ?? 0) + EDGE_PX;
  const maxLeft = (vv ? vv.offsetLeft + vv.width : window.innerWidth) - width - EDGE_PX;
  const maxTop = (vv ? vv.offsetTop + vv.height : window.innerHeight) - height - EDGE_PX;
  return { left: Math.max(minLeft, Math.min(maxLeft, x)), top: Math.max(minTop, Math.min(maxTop, y)) };
}

export interface TerminalLinkMenuProps {
  x: number;
  y: number;
  uri: string;
  onOpen: (uri: string) => void;
  onCopy: (uri: string) => void;
  onDismiss: () => void;
}

// Shown on touch devices instead of xterm's default tap-to-open behavior — a bare tap on a
// terminal link (e.g. an internal-only hostname with no public DNS) opens it immediately,
// leaving no way to copy the URL before Chrome navigates away from it.
export function TerminalLinkMenu({ x, y, uri, onOpen, onCopy, onDismiss }: TerminalLinkMenuProps) {
  const menuRef = useRef<HTMLUListElement>(null);

  // Keep the menu inside the visual viewport: an on-screen keyboard shrinks it without moving fixed elements.
  useLayoutEffect(() => {
    const el = menuRef.current;
    if (!el) return;
    const place = () => {
      const { left, top } = clampToViewport(x, y, el.offsetWidth, el.offsetHeight, window.visualViewport);
      el.style.left = `${left}px`;
      el.style.top = `${top}px`;
    };
    place();
    const vv = window.visualViewport;
    vv?.addEventListener("resize", place);
    return () => vv?.removeEventListener("resize", place);
  }, [x, y]);

  useEffect(() => {
    const dismiss = (reason: string) => {
      console.debug("[link-menu] dismissed:", reason);
      onDismiss();
    };
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") dismiss("escape");
    };
    const onMouseDown = (e: MouseEvent) => {
      if (menuRef.current && !menuRef.current.contains(e.target as Node)) dismiss("outside-mousedown");
    };
    // A soft keyboard opening or closing makes the browser scroll the page and resize the visual viewport; that is
    // not the user leaving the link. Only a deliberate scroll, well after the viewport settled, dismisses.
    const startY = window.scrollY;
    let viewportChangedAt = Date.now();
    const noteViewportChange = () => {
      viewportChangedAt = Date.now();
    };
    const onScroll = () => {
      if (Date.now() - viewportChangedAt < VIEWPORT_SETTLE_MS) return;
      if (Math.abs(window.scrollY - startY) < SCROLL_DISMISS_PX) return;
      dismiss("scroll");
    };
    const vv = window.visualViewport;

    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("mousedown", onMouseDown);
    window.addEventListener("scroll", onScroll, { passive: true });
    vv?.addEventListener("resize", noteViewportChange);
    vv?.addEventListener("scroll", noteViewportChange);

    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("mousedown", onMouseDown);
      window.removeEventListener("scroll", onScroll);
      vv?.removeEventListener("resize", noteViewportChange);
      vv?.removeEventListener("scroll", noteViewportChange);
    };
  }, [onDismiss]);

  const handleOpen = () => {
    onOpen(uri);
    onDismiss();
  };

  const handleCopy = () => {
    onCopy(uri);
    onDismiss();
  };

  return createPortal(
    <ul
      ref={menuRef}
      className={styles.menu}
      style={{ left: x, top: y }}
      data-testid="terminal-link-menu"
      role="menu"
    >
      <li role="none">
        <button className={styles.menuItem} role="menuitem" onClick={handleCopy}>
          {/* analytics-exempt */}Copy link
        </button>
      </li>
      <li role="none">
        <button className={styles.menuItem} role="menuitem" onClick={handleOpen}>
          {/* analytics-exempt */}Open link
        </button>
      </li>
    </ul>,
    document.body
  );
}
