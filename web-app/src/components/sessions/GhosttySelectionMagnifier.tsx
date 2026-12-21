"use client";

import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { createPortal } from "react-dom";
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import * as styles from "./XtermTerminal.css";
import { currentVisibleViewport, ghosttyMagnifierContent, magnifierPositionInViewport, type MagnifierContent } from "@/lib/terminal/ghosttyMagnifier";
import { rafThrottlePoint } from "@/lib/terminal/touchDrag";

interface Bubble extends MagnifierContent {
  left: number;
  top: number;
}

export interface GhosttyMagnifierControls {
  onSelectionMove: (x: number, y: number) => void;
  onSelectionEnd: () => void;
  /** Render this in the component tree; it portals to document.body so no transformed ancestor displaces `position: fixed`. */
  bubble: ReactNode;
}

/** The long-press selection loupe, with the xterm loupe's bubble and styles. Display only: never touches selection. */
export function useGhosttyMagnifier(getTerminal: () => GhosttyWebTerminal | null): GhosttyMagnifierControls {
  const [state, setState] = useState<Bubble | null>(null);
  const getTerminalRef = useRef(getTerminal);
  getTerminalRef.current = getTerminal;

  const [move, cancel] = useMemo(
    () =>
      rafThrottlePoint((x, y) => {
        const term = getTerminalRef.current();
        const content = term && ghosttyMagnifierContent(term, x, y);
        setState(content ? { ...content, ...magnifierPositionInViewport(x, y, currentVisibleViewport()) } : null);
      }),
    [],
  );
  useEffect(() => cancel, [cancel]);

  const bubble =
    state && typeof document !== "undefined"
      ? createPortal(
          <div className={styles.selectionMagnifier} data-testid="ghostty-selection-magnifier" aria-hidden="true" role="presentation" style={{ display: "block", left: state.left, top: state.top }}>
            {state.text.slice(0, state.cursorOffset)}
            <span className={styles.selectionMagnifierCursor}>{state.text.charAt(state.cursorOffset)}</span>
            {state.text.slice(state.cursorOffset + 1)}
          </div>,
          document.body,
        )
      : null;

  return {
    onSelectionMove: move,
    onSelectionEnd: () => {
      cancel();
      setState(null);
    },
    bubble,
  };
}
