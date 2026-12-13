import type { DiffFile } from "@/lib/utils/parseDiff";

const KEY_PREFIX = "ssq.diff.viewed.";

/** Storage key for one session's viewed marks. */
export const viewedStorageKey = (sessionKey: string) => `${KEY_PREFIX}${sessionKey}`;

/** Path → content hash of the version that was marked viewed. */
export type ViewedMarks = Map<string, string>;

/**
 * Identifies one file's change, independent of how much context the diff shows:
 * status, mode, blob ids and the added/removed lines (FNV-1a, 32 bit).
 */
export function fileContentHash(file: DiffFile): string {
  let h = 0x811c9dc5;
  const feed = (s: string) => {
    for (let i = 0; i < s.length; i++) h = Math.imul(h ^ s.charCodeAt(i), 0x01000193);
    h = Math.imul(h ^ 10, 0x01000193);
  };
  feed(`${file.status} ${file.oldFilename ?? ""} ${file.mode ?? ""} ${file.blobs ?? ""}`);
  for (const hunk of file.changes) {
    for (const line of hunk.lines) if (line.type !== "context") feed(line.content);
  }
  return (h >>> 0).toString(36);
}

export function loadViewed(sessionKey: string): ViewedMarks {
  try {
    const raw = window.localStorage.getItem(viewedStorageKey(sessionKey));
    const parsed: unknown = raw ? JSON.parse(raw) : {};
    if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return new Map();
    return new Map(Object.entries(parsed).filter((e): e is [string, string] => typeof e[1] === "string"));
  } catch {
    return new Map();
  }
}

export function saveViewed(sessionKey: string, marks: ViewedMarks): void {
  try {
    window.localStorage.setItem(viewedStorageKey(sessionKey), JSON.stringify(Object.fromEntries(marks)));
  } catch {
    // Quota/private mode: viewed state stays in memory only.
  }
}

/** Paths whose mark matches the content on screen; a file that changed since it was marked is not viewed. */
export function viewedPaths(marks: ViewedMarks, hashes: Map<string, string>): Set<string> {
  return new Set([...hashes].filter(([path, hash]) => marks.get(path) === hash).map(([path]) => path));
}
