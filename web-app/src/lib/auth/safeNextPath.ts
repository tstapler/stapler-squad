// Mirror of server/auth/safenext.go (ADR-006 decision 4). The vector tables are hand-mirrored: keep
// safeNextPath.test.ts, server/auth/safenext_test.go and server/safenext_drift_test.go in step.
// Returns `next` only if it is a same-origin path that cannot loop through login or smuggle an origin; else "/".

const ROOT = "/";
const MAX_NEXT_PATH_LEN = 2048;
const BAD_PERCENT = /%(?![0-9a-fA-F]{2})/;
const ENCODED_FORBIDDEN = ["%2f%2f", "%5c", "%0d", "%0a"];

function hasControlOrBackslash(s: string): boolean {
  for (const ch of s) {
    const c = ch.codePointAt(0) ?? 0;
    if (ch === "\\" || c < 0x20 || c === 0x7f) return true;
  }
  return false;
}

/** Collapses `.` and `..` segments like Go's path.Clean for an absolute path. */
function cleanPath(p: string): string {
  const out: string[] = [];
  for (const seg of p.split("/")) {
    if (seg === "" || seg === ".") continue;
    if (seg === "..") out.pop();
    else out.push(seg);
  }
  return "/" + out.join("/");
}

function isUnsafeForm(s: string): boolean {
  if (!s.startsWith("/") || s.startsWith("//") || hasControlOrBackslash(s)) return true;
  const queryAt = s.search(/[?#]/);
  const head = queryAt >= 0 ? s.slice(0, queryAt) : s;
  const p = cleanPath(head);
  return p === "/login" || p.startsWith("/login/") || p === "/auth" || p.startsWith("/auth/");
}

/** Decodes only the path part (up to `?` or `#`); null when it is malformed percent-encoding. */
function unescapePath(candidate: string): string | null {
  const queryAt = candidate.search(/[?#]/);
  const head = queryAt >= 0 ? candidate.slice(0, queryAt) : candidate;
  const tail = queryAt >= 0 ? candidate.slice(queryAt) : "";
  // Bytes decode as Latin-1: enough for the safety checks, never used to build output.
  // Like Go's url.PathUnescape: only a `%` without two hex digits is an error; undecodable bytes are fine.
  if (BAD_PERCENT.test(head)) return null;
  return head.replace(/%([0-9a-fA-F]{2})/g, (_, hex: string) => String.fromCharCode(parseInt(hex, 16))) + tail;
}

function isSameOriginPath(next: string): boolean {
  // Go's url.Parse rejects a malformed escape in the fragment (the query is not validated).
  const hashAt = next.indexOf("#");
  if (hashAt >= 0 && BAD_PERCENT.test(next.slice(hashAt + 1))) return false;
  try {
    const u = new URL(next, "http://same-origin.invalid");
    return u.origin === "http://same-origin.invalid";
  } catch {
    return false;
  }
}

export function safeNextPath(next: string | null | undefined): string {
  if (!next || next.length > MAX_NEXT_PATH_LEN || next[0] !== "/") return ROOT;
  const lower = next.toLowerCase();
  if (ENCODED_FORBIDDEN.some((enc) => lower.includes(enc))) return ROOT;

  let candidate = next;
  for (let round = 0; ; round++) {
    if (isUnsafeForm(candidate)) return ROOT;
    if (round === 2) break;
    const decoded = unescapePath(candidate);
    if (decoded === null) return ROOT;
    if (decoded === candidate) break;
    candidate = decoded;
  }
  return isSameOriginPath(next) ? next : ROOT;
}
