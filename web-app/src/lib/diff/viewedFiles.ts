const KEY_PREFIX = "ssq.diff.viewed.";

/** Storage key for one session's viewed-file set. */
export const viewedStorageKey = (sessionKey: string) => `${KEY_PREFIX}${sessionKey}`;

export function loadViewed(sessionKey: string): Set<string> {
  try {
    const raw = window.localStorage.getItem(viewedStorageKey(sessionKey));
    const parsed: unknown = raw ? JSON.parse(raw) : [];
    return new Set(Array.isArray(parsed) ? parsed.filter((p): p is string => typeof p === "string") : []);
  } catch {
    return new Set();
  }
}

export function saveViewed(sessionKey: string, viewed: Set<string>): void {
  try {
    window.localStorage.setItem(viewedStorageKey(sessionKey), JSON.stringify([...viewed]));
  } catch {
    // Quota/private mode: viewed state stays in memory only.
  }
}

/** Drops viewed marks for files no longer in the diff, so a file changed again later is not stuck "viewed" forever. */
export function pruneViewed(viewed: Set<string>, currentPaths: string[]): Set<string> {
  const live = new Set(currentPaths);
  const kept = [...viewed].filter((p) => live.has(p));
  return kept.length === viewed.size ? viewed : new Set(kept);
}
