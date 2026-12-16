import type { Terminal as XTerm } from "@xterm/xterm";
import { urlInBufferAt, type TerminalLinkSurface } from "./terminalLinkSurface";

/** Reads links from xterm's public buffer API, with cell size taken from the rendered screen's box. */
export function xtermLinkSurface(term: XTerm): TerminalLinkSurface {
  return {
    async linkAt(clientX, clientY) {
      try {
        const screen = term.element?.querySelector(".xterm-screen");
        if (!screen || term.cols <= 0 || term.rows <= 0) return undefined;
        const rect = screen.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return undefined;
        const col = Math.floor((clientX - rect.left) / (rect.width / term.cols));
        const viewRow = Math.floor((clientY - rect.top) / (rect.height / term.rows));
        if (col < 0 || col >= term.cols || viewRow < 0 || viewRow >= term.rows) return undefined;
        const buffer = term.buffer.active;
        return urlInBufferAt(buffer, col, buffer.viewportY + viewRow);
      } catch {
        return undefined;
      }
    },
  };
}
