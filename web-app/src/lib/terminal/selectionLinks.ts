const URL_CANDIDATE = /https?:\/\/[^\s<>"'`]+/gi;
const TRAILING_PUNCTUATION = /[.,;:!?'"]+$/;
const CLOSERS: Record<string, string> = { ")": "(", "]": "[", "}": "{" };

function count(text: string, ch: string): number {
  return text.split(ch).length - 1;
}

/** Drops sentence punctuation and any closing bracket that has no opener inside the URL. */
function trimCandidate(raw: string): string {
  let url = raw;
  for (;;) {
    const stripped = url.replace(TRAILING_PUNCTUATION, "");
    const last = stripped.slice(-1);
    const opener = CLOSERS[last];
    if (opener && count(stripped, last) > count(stripped, opener)) {
      url = stripped.slice(0, -1);
    } else if (stripped === url) {
      return url;
    } else {
      url = stripped;
    }
  }
}

/** The parsed URL when `text` is a well-formed http(s) URL, else null (javascript:, data:, file: and garbage all fail). */
export function parseSafeHttpUrl(text: string): URL | null {
  try {
    const url = new URL(text);
    return url.protocol === "http:" || url.protocol === "https:" ? url : null;
  } catch {
    return null;
  }
}

/** http(s) URLs in a selection, in order and de-duplicated, with trailing punctuation removed. */
export function extractHttpUrls(text: string): string[] {
  const found = new Set<string>();
  for (const match of text.matchAll(URL_CANDIDATE)) {
    const url = trimCandidate(match[0]);
    if (parseSafeHttpUrl(url)) found.add(url);
  }
  return [...found];
}
