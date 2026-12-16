import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { urlInBufferAt, type LinkBuffer, type TerminalLinkSurface } from "./terminalLinkSurface";
import { parseSafeHttpUrl } from "./selectionLinks";

/**
 * ghostty-web keeps its link detector (OSC 8 and URL regex) and cell metrics private. They give the best
 * answer, so they are used when present, but each is feature-detected: a ghostty-web upgrade that renames
 * one degrades to the public buffer scan and logs once, instead of taps silently opening nothing.
 */
interface GhosttyInternals {
  linkDetector?: { getLinkAt?: (col: number, row: number) => Promise<{ text: string } | undefined> };
  renderer?: { charWidth?: number; charHeight?: number };
}

const warned = new Set<string>();
function warnOnce(key: string, detail: string): void {
  if (warned.has(key)) return;
  warned.add(key);
  console.warn(`[ghostty-link] ${detail}; falling back to the public buffer API`);
}

/** Test hook: forget which degradations were already logged. */
export function resetGhosttyLinkWarnings(): void {
  warned.clear();
}

export function ghosttyLinkSurface(term: GhosttyWebTerminal): TerminalLinkSurface {
  const internals = term as unknown as GhosttyInternals;
  return {
    async linkAt(clientX, clientY) {
      try {
        const canvas = term.element?.querySelector("canvas");
        if (!canvas || term.cols <= 0 || term.rows <= 0) return undefined;
        const rect = canvas.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) return undefined;

        const charWidth = internals.renderer?.charWidth ?? rect.width / term.cols;
        const charHeight = internals.renderer?.charHeight ?? rect.height / term.rows;
        const col = Math.floor((clientX - rect.left) / charWidth);
        const viewRow = Math.floor((clientY - rect.top) / charHeight);
        if (col < 0 || col >= term.cols || viewRow < 0 || viewRow >= term.rows) return undefined;

        // Absolute row: scrollback lines, then the screen. getViewportY counts lines scrolled back from the bottom.
        const scrollback = term.getScrollbackLength();
        const top = Math.max(0, Math.floor(term.getViewportY()));
        const row = top > 0 ? (viewRow < top ? scrollback - top + viewRow : scrollback + (viewRow - top)) : scrollback + viewRow;

        const detect = internals.linkDetector?.getLinkAt;
        if (detect) {
          try {
            const hit = await detect.call(internals.linkDetector, col, row);
            return hit && parseSafeHttpUrl(hit.text) ? hit.text : undefined;
          } catch (err) {
            warnOnce("detector-threw", `link detector threw (${String(err)})`);
          }
        } else {
          warnOnce("detector-missing", "term.linkDetector is gone");
        }
        return urlInBufferAt(term.buffer.active as LinkBuffer, col, row);
      } catch {
        return undefined;
      }
    },
  };
}
