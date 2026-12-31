// The only place outside an impl that touches raw History; every impl shares it so foreign state survives the same way.

const TRAY_MARKER = "ssqTray";

export function replaceSearchInHistory(search: string): void {
  const query = search === "" || search.startsWith("?") ? search : `?${search}`;
  window.history.replaceState(window.history.state, "", query === "" ? window.location.pathname : query);
}

export function replaceHashInHistory(hash: string): void {
  const url = hash
    ? `${window.location.pathname}${window.location.search}${hash.startsWith("#") ? hash : `#${hash}`}`
    : window.location.pathname + window.location.search;
  window.history.replaceState(window.history.state, "", url);
}

export function pushHistoryMarkerInHistory(key: string, value: unknown, replace = false): void {
  const state = { ...(window.history.state ?? {}), [key]: value };
  if (replace) window.history.replaceState(state, "");
  else window.history.pushState(state, "");
}

/** Seam over `window.location.assign`, which jsdom will not let a test stub. */
export const browserNavigation = {
  assign: (path: string): void => window.location.assign(path),
};

/** Same-origin paths only: a scheme, `//host` or backslash form would leave the site. */
export function assertSameOriginPath(path: string): void {
  if (!path.startsWith("/") || path.startsWith("//") || path.includes("\\")) {
    throw new Error(`assignLocation: refusing non-path target ${JSON.stringify(path)}`);
  }
}

export function pushTrayEntryInHistory(replace = false): void {
  pushHistoryMarkerInHistory(TRAY_MARKER, true, replace);
}
