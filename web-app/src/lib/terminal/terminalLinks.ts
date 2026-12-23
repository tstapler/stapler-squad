import { parseSafeHttpUrl } from "./selectionLinks";

/**
 * Mirrors @xterm/addon-web-links' default handler (window.open + null opener) so the link menus and ghostty open links the same way (xterm desktop still uses the addon's own handler, bounded by its http(s)-only matcher).
 * Only http(s) opens: an OSC 8 hyperlink can carry any scheme, and a `javascript:` URL would run in a window that
 * inherits this origin. Returns false when the link was refused or the popup blocked.
 */
export function openLinkInNewWindow(uri: string): boolean {
  const safe = parseSafeHttpUrl(uri);
  if (!safe) {
    console.warn("[terminal] refusing to open a non-http(s) link, scheme:", uri.split(":", 1)[0].slice(0, 16));
    return false;
  }
  const newWindow = window.open();
  if (!newWindow) return false;
  try {
    newWindow.opener = null;
  } catch {
    // Some browsers throw when reassigning opener; navigation still proceeds.
  }
  newWindow.location.href = safe.href;
  return true;
}
