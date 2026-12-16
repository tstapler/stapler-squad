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

/** The http(s) URL in `text` that covers the character at `offset`, trailing punctuation excluded. */
export function urlAtOffset(text: string, offset: number): string | undefined {
  for (const match of text.matchAll(URL_CANDIDATE)) {
    const start = match.index ?? 0;
    const url = trimCandidate(match[0]);
    if (offset >= start && offset < start + url.length && parseSafeHttpUrl(url)) return url;
  }
  return undefined;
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

const WRAPPERS: Record<string, string> = { '"': '"', "'": "'", "`": "`", "(": ")", "[": "]", "<": ">", "{": "}" };

/** Strips one matching leading/trailing wrapper pair, e.g. `<https://x>` or `("https://x").`. */
function unwrapPair(text: string): string {
  const closer = WRAPPERS[text[0]];
  if (!closer) return text;
  const body = text.replace(/[.,;:!?]+$/, "");
  return body.length > 2 && body.endsWith(closer) ? body.slice(1, -1) : text;
}

/**
 * The URL when the whole selection is one URL (trailing sentence punctuation tolerated), else null.
 * A selection that merely contains a URL, or a hard-wrapped URL (the wrap leaves whitespace inside),
 * gets no link: the first whitespace-delimited chunk would be truncated and open the wrong page.
 */
export function wholeSelectionUrl(text: string): string | null {
  const trimmed = unwrapPair(text.trim());
  if (/\s/.test(trimmed)) return null;
  const url = extractHttpUrls(trimmed)[0];
  return url && trimmed.startsWith(url) ? url : null;
}
