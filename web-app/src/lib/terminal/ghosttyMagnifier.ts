/**
 * Selection loupe for ghostty-web: the row text under the finger, read from ghostty's public buffer API, plus a
 * bubble position that stays inside the visual viewport (the on-screen keyboard shrinks it, not the layout viewport).
 * Row slicing and placement reuse the xterm loupe's pure helpers in touchDrag.ts. Display only.
 */
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { computeMagnifierPosition, getTerminalRowText, pointToCell, type RowTextSource } from "./touchDrag";
import type { BufferLike } from "./ghosttyWebLinks";

export interface MagnifierContent {
  text: string;
  cursorOffset: number;
}

export interface VisibleViewport {
  width: number;
  offsetLeft: number;
  offsetTop: number;
}

/** Adapts ghostty's cell-based buffer lines to the `translateToString` slice getTerminalRowText reads. */
function rowTextSource(term: GhosttyWebTerminal): RowTextSource {
  const buffer = term.buffer.active as unknown as BufferLike;
  const scrollback = term.getScrollbackLength();
  const top = Math.max(0, Math.floor(term.getViewportY()));
  return {
    cols: term.cols,
    buffer: {
      active: {
        // Absolute buffer row of the viewport's top line: getViewportY counts lines scrolled back from the bottom.
        viewportY: Math.max(0, scrollback - top),
        getLine(row: number) {
          const line = buffer.getLine(row);
          if (!line) return undefined;
          return {
            translateToString(_trim: boolean, start = 0, end = term.cols) {
              let out = "";
              for (let x = start; x < end; x++) out += line.getCell(x)?.getChars() || " ";
              return out;
            },
          };
        },
      },
    },
  };
}

/** Row text window under a viewport point, or null when the point is outside the grid or the terminal is not measurable. */
export function ghosttyMagnifierContent(term: GhosttyWebTerminal, clientX: number, clientY: number): MagnifierContent | null {
  const canvas = term.element?.querySelector("canvas");
  if (!canvas || term.cols <= 0 || term.rows <= 0) return null;
  const rect = canvas.getBoundingClientRect();
  if (rect.width <= 0 || rect.height <= 0) return null;
  const internals = term as unknown as { renderer?: { charWidth?: number; charHeight?: number } };
  const cellW = internals.renderer?.charWidth ?? rect.width / term.cols;
  const cellH = internals.renderer?.charHeight ?? rect.height / term.rows;
  const { col, row } = pointToCell(clientX, clientY, { rect, cellW, cellH, maxCol: term.cols - 1, maxRow: term.rows - 1 });
  return getTerminalRowText(rowTextSource(term), row, col);
}

/** Top-left of the bubble: the xterm placement computed in visual-viewport space, then shifted back to layout coordinates. */
export function magnifierPositionInViewport(clientX: number, clientY: number, vv: VisibleViewport): { left: number; top: number } {
  const { left, top } = computeMagnifierPosition(clientX - vv.offsetLeft, clientY - vv.offsetTop, vv.width);
  return { left: left + vv.offsetLeft, top: top + vv.offsetTop };
}

export function currentVisibleViewport(): VisibleViewport {
  const vv = window.visualViewport;
  return vv ? { width: vv.width, offsetLeft: vv.offsetLeft, offsetTop: vv.offsetTop } : { width: window.innerWidth, offsetLeft: 0, offsetTop: 0 };
}
