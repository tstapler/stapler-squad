// Builds the copyable sign-in command (ADR-006). Every interpolated piece is allowlisted first, so a
// hostile origin, label or server hint can never reach the shell string; `next` has no entry point.

export const WORKSPACE_PLACEHOLDER = "WORKSPACE_NAME";
export const DEFAULT_HEADER_PATH = ".stapler-squad/auth/local-api-token.header";
export const WORKSPACE_LABEL_KEY = "stapler-squad.workspace-label";

/** Loopback mint address on the workspace. Assumes the default port: the server cannot tell the page its port today. */
const LOCAL_MINT_URL = "http://localhost:8543/auth/local-login/code";

const LABEL_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$/;
const ORIGIN_PATTERN = /^https?:\/\/[A-Za-z0-9.-]+(:[0-9]{1,5})?$/;
const HEADER_HINT_PATTERN = /^[A-Za-z0-9._][A-Za-z0-9._/-]{0,200}\.header$/;
const CODE_PATTERN = /^[A-Za-z0-9_-]{1,256}$/;
const UNSAFE_LINK_CHARS = /[\u0000- \u007f]/;
const LOGIN_PATH = "/auth/local-login";

/** Single-quotes `s` for a POSIX shell; the only character needing care is `'` itself. */
export function shQuote(s: string): string {
  return `'${s.replace(/'/g, `'\\''`)}'`;
}

export function isValidWorkspaceLabel(label: string): boolean {
  return LABEL_PATTERN.test(label);
}

export function isValidOrigin(origin: string): boolean {
  return ORIGIN_PATTERN.test(origin);
}

/** The hint when it is a safe relative path with no `..` segment, else undefined. */
export function safeHeaderHint(hint: string | undefined): string | undefined {
  if (hint === undefined || !HEADER_HINT_PATTERN.test(hint)) return undefined;
  return hint.split("/").includes("..") ? undefined : hint;
}

/** True when the command will use the default header path (hint absent or rejected): the page adds a note. */
export function usesDefaultHeaderPath(hint: string | undefined): boolean {
  return safeHeaderHint(hint) === undefined;
}

/**
 * `work ssh <label> -- '<remote>'`, or null when the page origin fails the allowlist. An invalid or
 * absent label gives the bare placeholder word, an invalid or absent hint the default header path.
 * The remote command is quoted once, as a unit (ADR-006 decision 2), and holds no single quote.
 */
export function signInCommand(origin: string, workspaceLabel?: string, headerHint?: string): string | null {
  if (!isValidOrigin(origin)) return null;
  const label = workspaceLabel !== undefined && isValidWorkspaceLabel(workspaceLabel) ? workspaceLabel : WORKSPACE_PLACEHOLDER;
  return `work ssh ${label} -- ${shQuote(mintScript(LOCAL_MINT_URL, origin, headerHint))}`;
}

/** The same command for a server on this computer: no workspace to ssh into. */
export function localSignInCommand(origin: string, headerHint?: string): string | null {
  return isValidOrigin(origin) ? `sh -c ${shQuote(mintScript(`${origin}${LOGIN_PATH}/code`, origin, headerHint))}` : null;
}

export function isLoopbackOrigin(origin: string): boolean {
  return /^https?:\/\/(localhost|127\.0\.0\.1)(:[0-9]{1,5})?$/.test(origin);
}

/** Mints a one-time code at `mintUrl` and prints the sign-in link. Callers allowlist `origin` first. */
function mintScript(mintUrl: string, origin: string, headerHint?: string): string {
  const headerPath = safeHeaderHint(headerHint) ?? DEFAULT_HEADER_PATH;
  const mint = `curl -fsS -X POST -H @"$HOME/${headerPath}" ${mintUrl}`;
  // sed prints only a well-formed code and tr strips anything else, so an error body never becomes a link.
  const extractCode = String.raw`sed -n "s/.*\"code\":\"\([A-Za-z0-9_-]*\)\".*/\1/p" | tr -cd "A-Za-z0-9_-"`;
  const link = `${origin}${LOGIN_PATH}?code=$code`;
  return (
    `code=$(${mint} | ${extractCode}); ` +
    `[ -n "$code" ] && echo "${link}" || { echo "Could not mint a sign-in link" >&2; exit 1; }`
  );
}

/**
 * Accepts only a link on this page's own origin to the code-exchange path with exactly one safe
 * `code`, and returns the rebuilt relative URL; anything else is null. The pasted text itself is
 * never navigated to.
 */
export function parseSignInLink(input: string, origin: string): string | null {
  const text = input.trim();
  // URL parsing silently strips tabs and newlines, so a control character must be refused up front.
  if (text === "" || UNSAFE_LINK_CHARS.test(text)) return null;
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return null;
  }
  if (url.origin !== origin || url.pathname !== LOGIN_PATH || url.hash !== "" || url.username !== "" || url.password !== "") {
    return null;
  }
  const match = /^\?code=([^&=#]*)$/.exec(url.search);
  if (!match || !CODE_PATTERN.test(match[1])) return null;
  return `${LOGIN_PATH}?code=${match[1]}`;
}

/** The remembered workspace label, or undefined when absent, unreadable or failing the allowlist. */
export function readWorkspaceLabel(): string | undefined {
  try {
    const stored = window.localStorage.getItem(WORKSPACE_LABEL_KEY);
    if (stored !== null && isValidWorkspaceLabel(stored)) return stored;
    if (stored !== null) window.localStorage.removeItem(WORKSPACE_LABEL_KEY);
  } catch {
    // Storage can be disabled; the placeholder form still works.
  }
  return undefined;
}

/** Stores a valid label (an empty or invalid one clears it); never throws. */
export function writeWorkspaceLabel(label: string): void {
  try {
    if (isValidWorkspaceLabel(label)) window.localStorage.setItem(WORKSPACE_LABEL_KEY, label);
    else window.localStorage.removeItem(WORKSPACE_LABEL_KEY);
  } catch {
    // Same as above.
  }
}
