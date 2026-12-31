/**
 * A Ghostty counterpart of @xterm/addon-web-links 0.12 (same constructor, options and detection rules), so a
 * renderer swap cannot change which text is a link or what a click does. Ported from that addon's
 * WebLinkProvider/LinkComputer; the differential suite in __tests__/ghosttyWebLinks.differential.test.ts runs the
 * real addon and this one on the same buffers.
 *
 * Parity with the xterm addon:
 *  - the strict URL regex (or `options.urlRegex`), each match validated with `new URL`;
 *  - links soft-wrapped over several rows are one link; the window grows over wrapped rows and stops at a row
 *    holding whitespace or after 2048 characters;
 *  - `handler(event, uri)` on click (default: the safe opener), `hover` and `leave` callbacks, `dispose()`.
 *
 * Deliberate differences, each forced by ghostty-web:
 *  - ranges are 0-based inclusive buffer coordinates, as ghostty's LinkDetector expects (`hover` still receives
 *    the xterm-style 1-based range);
 *  - ghostty calls `activate` on every click, so the addon applies xterm's rules itself: primary button only,
 *    press and release within a few pixels (a drag-select is not a click), no active selection, and, while the
 *    app tracks the mouse, Ctrl/Cmd so the app still receives plain clicks;
 *  - ghostty's own regex provider reads one row, opens non-http(s) schemes and needs Ctrl/Cmd; `activate` removes it
 *    (feature-detected, with one warning) so this provider is the only detector of plain-text URLs.
 */
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { openLinkInNewWindow } from "./terminalLinks";

/** Same expression as @xterm/addon-web-links' strictUrlRegex. */
export const STRICT_URL_REGEX = /(https?|HTTPS?):[/]{2}[^\s"'!*(){}|\\\^<>`]*[^\s"':,.!?{}|\\\^~\[\]`()<>]/;
const MAX_WINDOW_CHARS = 2048;
/** A press and release this far apart (px) is a drag, not a click. */
const CLICK_SLOP_PX = 4;

export interface BufferCellLike {
  getChars(): string;
  getWidth(): number;
}
export interface BufferLineLike {
  readonly length: number;
  readonly isWrapped: boolean;
  getCell(x: number): BufferCellLike | undefined;
}
export interface BufferLike {
  getLine(y: number): BufferLineLike | undefined;
}

export interface BufferPosition {
  x: number;
  y: number;
}
/** 0-based inclusive buffer coordinates; `y` indexes the whole buffer (0 = top of scrollback). */
export interface WebLinkRange {
  start: BufferPosition;
  end: BufferPosition;
}
export interface WebLink {
  text: string;
  range: WebLinkRange;
}

interface RowChars {
  text: string;
  /** One entry per UTF-16 unit of `text`: the buffer cell it came from. */
  at: BufferPosition[];
}

/** One string unit per cell, so blank and wide-glyph cells keep their column; trailing blanks trimmed like translateToString(true). */
function rowChars(line: BufferLineLike, y: number): RowChars {
  let text = "";
  const at: BufferPosition[] = [];
  let skip = false;
  let contentLen = 0; // a written space is content; only never-written cells are trimmed, like translateToString(true)
  for (let x = 0; x < line.length; x++) {
    const cell = line.getCell(x);
    const width = cell?.getWidth() ?? 1;
    if (skip) {
      skip = false;
      if (width === 0 || !cell?.getChars()) continue;
    }
    if (width === 0) continue;
    const raw = cell?.getChars() ?? "";
    const chars = raw || " ";
    for (let i = 0; i < chars.length; i++) {
      text += chars[i];
      at.push({ x, y });
    }
    if (raw) contentLen = text.length;
    if (width === 2) skip = true;
  }
  return { text: text.slice(0, contentLen), at: at.slice(0, contentLen) };
}

/** Leading indent of a hard-broken URL continuation (Claude Code's UI indents its wrapped lines by a few cells). */
const MAX_CONTINUATION_INDENT = 4;

/** True when the row's content reaches the last column, so a UI that broke the line had no room left. */
function isFullWidth(line: BufferLineLike, row: RowChars): boolean {
  const lastCell = row.at[row.at.length - 1];
  return !!lastCell && lastCell.x >= line.length - 2;
}

/** `row` minus a 1-4 cell indent, or undefined when it has no such indent, nothing after it, or the rest holds a space (prose, not a URL tail). */
function withoutIndent(row: RowChars): RowChars | undefined {
  const indent = row.text.length - row.text.trimStart().length;
  if (indent < 1 || indent > MAX_CONTINUATION_INDENT || indent >= row.text.length) return undefined;
  const rest = row.text.slice(indent);
  return rest.includes(" ") ? undefined : { text: rest, at: row.at.slice(indent) };
}

/**
 * A URL a UI broke with a real newline (no `isWrapped`): `prev` is full-width and ends inside an unfinished
 * `http(s)://` token (or is itself such a continuation), and `next` is a short indent followed by a space-free run.
 * Returns `next` without the indent, or undefined when it is not a continuation (unrelated lines are never glued).
 */
function hardBrokenContinuation(prev: BufferLineLike, prevRow: RowChars, next: RowChars): RowChars | undefined {
  if (!isFullWidth(prev, prevRow)) return undefined;
  const lastToken = prevRow.text.slice(prevRow.text.lastIndexOf(" ") + 1);
  const prevOwn = withoutIndent(prevRow);
  const prevIsUrlOrContinuation = /^(https?|HTTPS?):[/]{2}/.test(lastToken) || (!!prevOwn && !prevOwn.text.includes(" "));
  return prevIsUrlOrContinuation ? withoutIndent(next) : undefined;
}

/** Rows above `y` (top first, indents stripped) that a hard-broken URL ending on `y` started on; [] if none. */
function hardBrokenAbove(buffer: BufferLike, y: number, current: RowChars): RowChars[] {
  const chain: RowChars[] = [];
  let below = current;
  for (let top = y - 1; top >= 0 && chain.length < 64; top--) {
    const l = buffer.getLine(top);
    const lower = buffer.getLine(top + 1);
    if (!l || !lower || lower.isWrapped) return [];
    const row = rowChars(l, top);
    if (!hardBrokenContinuation(l, row, below)) return [];
    const lastToken = row.text.slice(row.text.lastIndexOf(" ") + 1);
    if (/^(https?|HTTPS?):[/]{2}/.test(lastToken)) return [row, ...chain];
    const own = withoutIndent(row);
    if (!own) return [];
    chain.unshift(own);
    below = row;
  }
  return [];
}

/** The rows around `y` that one logical line spans, per the xterm addon's windowing rules plus hard-broken URLs. */
function windowRows(buffer: BufferLike, y: number): RowChars[] {
  const line = buffer.getLine(y);
  if (!line) return [];
  const current = rowChars(line, y);
  const above: RowChars[] = [];
  if (line.isWrapped && current.text[0] !== " ") {
    let length = 0;
    for (let top = y - 1, l = buffer.getLine(top); l && length < MAX_WINDOW_CHARS; l = buffer.getLine(--top)) {
      const row = rowChars(l, top);
      length += row.text.length;
      above.push(row);
      if (!l.isWrapped || row.text.includes(" ")) break;
    }
    above.reverse();
  }
  let rows = [...above, current];
  // Hard-broken continuation of the rows above: the URL starts on an earlier row and this one is indent plus the rest.
  if (!line.isWrapped) {
    const stripped = withoutIndent(current);
    const prefix = stripped ? hardBrokenAbove(buffer, y, current) : [];
    if (stripped && prefix.length) rows = [...prefix, stripped];
  }
  let length = 0;
  for (let bottom = y + 1, l = buffer.getLine(bottom); l && length < MAX_WINDOW_CHARS; l = buffer.getLine(++bottom)) {
    const row = rowChars(l, bottom);
    const tail = rows[rows.length - 1];
    const prev = buffer.getLine(bottom - 1);
    const hard = !l.isWrapped && prev ? hardBrokenContinuation(prev, tail, row) : undefined;
    if (!l.isWrapped && !hard) break;
    const next = hard ?? row;
    length += next.text.length;
    rows.push(next);
    if (next.text.includes(" ")) break;
  }
  return rows;
}

/** Mirrors the xterm addon: the matched text must survive `new URL` with its own host as a prefix. */
function isUrl(urlString: string): boolean {
  try {
    const url = new URL(urlString);
    const base = url.password && url.username
      ? `${url.protocol}//${url.username}:${url.password}@${url.host}`
      : url.username
        ? `${url.protocol}//${url.username}@${url.host}`
        : `${url.protocol}//${url.host}`;
    return urlString.toLocaleLowerCase().startsWith(base.toLocaleLowerCase());
  } catch {
    return false;
  }
}

/** The links on buffer row `y`, including those that continue from or into neighbouring wrapped rows. */
export function computeWebLinks(buffer: BufferLike, y: number, regex: RegExp = STRICT_URL_REGEX): WebLink[] {
  const rows = windowRows(buffer, y);
  if (rows.length === 0) return [];
  const text = rows.map((r) => r.text).join("");
  const at = rows.flatMap((r) => r.at);
  const rex = new RegExp(regex.source, regex.flags.includes("g") ? regex.flags : `${regex.flags}g`);
  const links: WebLink[] = [];
  for (let m = rex.exec(text); m; m = rex.exec(text)) {
    if (m[0].length === 0) {
      rex.lastIndex++;
      continue;
    }
    if (!isUrl(m[0])) continue;
    const start = at[m.index];
    const end = at[m.index + m[0].length - 1];
    if (!start || !end || y < start.y || y > end.y) continue;
    links.push({ text: m[0], range: { start, end } });
  }
  return links;
}

/** The link covering cell (col, row), if any. */
export function webLinkAt(buffer: BufferLike, col: number, row: number, regex?: RegExp): WebLink | undefined {
  return computeWebLinks(buffer, row, regex).find(({ range: { start, end } }) => {
    if (row < start.y || row > end.y) return false;
    return (row > start.y || col >= start.x) && (row < end.y || col <= end.x);
  });
}

/** The range handed to `hover`: xterm-style, 1-based, end column inclusive. */
export interface ViewportRange {
  start: BufferPosition;
  end: BufferPosition;
}

export interface GhosttyWebLinksOptions {
  hover?(event: MouseEvent, text: string, location: ViewportRange): void;
  leave?(event: MouseEvent, text: string): void;
  urlRegex?: RegExp;
}

export const OWN_LINK = Symbol("ssq.webLink");

interface DetectorInternals {
  linkDetector?: { providers?: unknown[]; invalidateCache?: () => void };
}

const warned = new Set<string>();
function warnOnce(key: string, detail: string): void {
  if (warned.has(key)) return;
  warned.add(key);
  console.warn(`[ghostty-web-links] ${detail}`);
}

/** Test hook: forget which degradations were already logged. */
export function resetWebLinksWarnings(): void {
  warned.clear();
}

/** Removes ghostty's built-in plain-URL provider (identified by its row-to-text helper). Returns whether one was removed. */
export function removeBuiltinUrlProvider(term: GhosttyWebTerminal): boolean {
  const detector = (term as unknown as DetectorInternals).linkDetector;
  const providers = detector?.providers;
  const index = Array.isArray(providers) ? providers.findIndex((p) => typeof (p as { lineToText?: unknown })?.lineToText === "function") : -1;
  if (!detector || !providers || index < 0) {
    warnOnce("builtin-missing", "ghostty's built-in URL provider was not found; its Ctrl/Cmd+click links stay active");
    return false;
  }
  providers.splice(index, 1);
  detector.invalidateCache?.();
  return true;
}

function defaultHandler(_event: MouseEvent, uri: string): void {
  openLinkInNewWindow(uri);
}

export class GhosttyWebLinksAddon {
  private term: GhosttyWebTerminal | undefined;
  private provider: { provideLinks: (y: number, cb: (links: unknown[] | undefined) => void) => void } | undefined;
  private lastMouse: MouseEvent | undefined;
  private down: { x: number; y: number } | undefined;
  private removeListeners: (() => void) | undefined;
  private resizeSub: { dispose(): void } | undefined;

  constructor(
    private readonly handler: (event: MouseEvent, uri: string) => void = defaultHandler,
    private readonly options: GhosttyWebLinksOptions = {},
  ) {}

  activate(term: GhosttyWebTerminal): void {
    if (typeof term.registerLinkProvider !== "function") {
      warnOnce("no-register", "ghostty-web has no registerLinkProvider; web links are disabled");
      return;
    }
    this.term = term;
    const regex = this.options.urlRegex ?? STRICT_URL_REGEX;
    removeBuiltinUrlProvider(term);
    this.provider = {
      provideLinks: (y, callback) => {
        const buffer = term.buffer?.active as BufferLike | undefined;
        const links = buffer ? computeWebLinks(buffer, y, regex) : [];
        callback(links.length ? links.map((link) => this.toGhosttyLink(link)) : undefined);
      },
    };
    term.registerLinkProvider(this.provider as Parameters<GhosttyWebTerminal["registerLinkProvider"]>[0]);

    // ghostty only drops its link cache on write(); a reflow with no output would leave ranges pointing at moved cells.
    this.resizeSub = term.onResize?.(() => (term as unknown as DetectorInternals).linkDetector?.invalidateCache?.());

    const el = term.element;
    if (el) {
      const onDown = (e: MouseEvent) => (this.down = { x: e.clientX, y: e.clientY });
      const onMove = (e: MouseEvent) => (this.lastMouse = e);
      el.addEventListener("mousedown", onDown, true);
      el.addEventListener("mousemove", onMove);
      this.removeListeners = () => {
        el.removeEventListener("mousedown", onDown, true);
        el.removeEventListener("mousemove", onMove);
      };
    }
  }

  dispose(): void {
    this.resizeSub?.dispose();
    this.resizeSub = undefined;
    this.removeListeners?.();
    this.removeListeners = undefined;
    const detector = (this.term as unknown as DetectorInternals | undefined)?.linkDetector;
    const providers = detector?.providers;
    if (Array.isArray(providers) && this.provider) {
      const i = providers.indexOf(this.provider);
      if (i >= 0) providers.splice(i, 1);
      detector?.invalidateCache?.();
    }
    this.provider = undefined;
    this.term = undefined;
  }

  private toGhosttyLink({ text, range }: WebLink) {
    const viewport: ViewportRange = { start: { x: range.start.x + 1, y: range.start.y + 1 }, end: { x: range.end.x + 1, y: range.end.y + 1 } };
    return {
      [OWN_LINK]: true,
      text,
      range,
      activate: (event: MouseEvent) => this.activateLink(event, text),
      hover: (hovered: boolean) => {
        const event = this.lastMouse;
        if (!event) return;
        if (hovered) this.options.hover?.(event, text, viewport);
        else this.options.leave?.(event, text);
      },
    };
  }

  private activateLink(event: MouseEvent, uri: string): void {
    if (!this.term || event.button !== 0) return;
    const down = this.down;
    if (down && Math.hypot(event.clientX - down.x, event.clientY - down.y) > CLICK_SLOP_PX) return;
    // The click is delivered after an await in ghostty, so the terminal may have been disposed meanwhile.
    try {
      if (this.term?.hasSelection()) return;
      if (this.term?.hasMouseTracking() && !(event.ctrlKey || event.metaKey)) return;
    } catch {
      return;
    }
    this.handler(event, uri);
  }
}
