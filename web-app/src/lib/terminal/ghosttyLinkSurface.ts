import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import type { TerminalLinkSurface } from "./terminalLinkSurface";
import { OWN_LINK, webLinkAt, type BufferLike } from "./ghosttyWebLinks";
import { parseSafeHttpUrl } from "./selectionLinks";
import { openLinkInNewWindow } from "./terminalLinks";

/**
 * Plain URLs resolve from the public buffer API. ghostty-web's private link detector (OSC 8 hyperlinks) and cell
 * metrics are used when present but feature-detected: a ghostty-web upgrade that renames one degrades and logs
 * once, instead of taps silently opening nothing.
 */
interface GhosttyInternals {
  linkDetector?: { getLinkAt?: (col: number, row: number) => Promise<{ text: string } | undefined> };
  renderer?: { charWidth?: number; charHeight?: number };
}

const warned = new Set<string>();
function warnOnce(key: string, detail: string): void {
  if (warned.has(key)) return;
  warned.add(key);
  console.warn(`[ghostty-link] ${detail}`);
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

        // The same detector GhosttyWebLinksAddon registers (xterm's web-links rules, wrapped rows joined). The private
        // link detector still answers what a text scan cannot see: OSC 8 hyperlinks whose text is not a URL.
        const scanned = term.buffer?.active ? webLinkAt(term.buffer.active as BufferLike, col, row) : undefined;
        if (scanned) return scanned.text;

        const detect = internals.linkDetector?.getLinkAt;
        if (!detect) {
          warnOnce("detector-missing", "term.linkDetector is gone, so OSC 8 hyperlinks cannot be resolved");
          return undefined;
        }
        try {
          const hit = await detect.call(internals.linkDetector, col, row);
          return hit && parseSafeHttpUrl(hit.text) ? hit.text : undefined;
        } catch (err) {
          warnOnce("detector-threw", `link detector threw (${String(err)})`);
          return undefined;
        }
      } catch {
        return undefined;
      }
    },
  };
}

interface ActivatableLink {
  text: string;
  activate?: (event: MouseEvent) => void;
  [key: string]: unknown;
}

/**
 * A plain click opens the link, matching xterm's web-links addon (ghostty-web alone required Ctrl/Cmd, so a styled link
 * looked dead). A click that ends a drag-selection is not a link click, so it is ignored unless Ctrl/Cmd is held.
 */
function activateGhosttyLink(term: GhosttyWebTerminal, event: MouseEvent, uri: string): void {
  if (event.button > 0) return;
  const modified = event.ctrlKey || event.metaKey;
  if (!modified && term.hasSelection?.()) return;
  openLinkInNewWindow(uri);
}

/**
 * ghostty-web opens a Ctrl/Cmd+clicked OSC 8 hyperlink itself with window.open on the raw URI, whatever its scheme
 * (file:, data: or javascript:). Wrap its detector so a non-http(s) link is not offered at all and an http(s) one
 * activates through the allow-listed opener on a plain click. Links from GhosttyWebLinksAddon pass through untouched.
 * The wrapped object is cached per original link so ghostty's hover bookkeeping sees a stable identity. Feature-detected.
 * Returns whether the guard could be installed.
 */
export function guardGhosttyLinkActivation(term: GhosttyWebTerminal): boolean {
  const detector = (term as unknown as GhosttyInternals).linkDetector as
    | { getLinkAt?: (col: number, row: number) => Promise<ActivatableLink | undefined> }
    | undefined;
  const original = detector?.getLinkAt;
  if (!detector || !original) {
    warnOnce("guard-detector-missing", "term.linkDetector is gone, so ghostty's own link clicks are not guarded");
    return false;
  }
  const wrapped = new WeakMap<object, ActivatableLink>();
  detector.getLinkAt = async (col, row) => {
    const link = await original.call(detector, col, row);
    if (!link || (link as unknown as Record<symbol, unknown>)[OWN_LINK]) return link;
    if (!parseSafeHttpUrl(link.text)) return undefined;
    let safe = wrapped.get(link);
    if (!safe) {
      safe = { ...link, activate: (event) => activateGhosttyLink(term, event, link.text) };
      wrapped.set(link, safe);
    }
    return safe;
  };
  return true;
}
