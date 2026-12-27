/**
 * Fake terminal buffers for comparing @xterm/addon-web-links with GhosttyWebLinksAddon on identical content.
 * A row is text plus a wrapped flag; wide (CJK/emoji) glyphs take two cells, the second a width-0 tail.
 */
import { WebLinksAddon } from "@xterm/addon-web-links";
import type { Terminal as XTerm } from "@xterm/xterm";
import { computeWebLinks, type BufferLike, type WebLinkRange } from "../ghosttyWebLinks";

export const COLS = 80;

export type Row = readonly [text: string, wrapped: boolean];
interface Cell {
  chars: string;
  width: number;
}

const isWide = (cp: number) => (cp >= 0x1100 && cp <= 0x115f) || (cp >= 0x2e80 && cp <= 0xa4cf) || (cp >= 0xac00 && cp <= 0xd7a3) || (cp >= 0xff00 && cp <= 0xff60) || cp >= 0x1f300;

/** "\0" is a never-written cell (empty chars, width 1), as xterm and ghostty leave them. */
function cellsOf(text: string): Cell[] {
  const cells: Cell[] = [];
  for (const ch of text) {
    if (ch === "\0") cells.push({ chars: "", width: 1 });
    else if (isWide(ch.codePointAt(0) as number)) cells.push({ chars: ch, width: 2 }, { chars: "", width: 0 });
    else cells.push({ chars: ch, width: 1 });
  }
  while (cells.length < COLS) cells.push({ chars: "", width: 1 });
  return cells.slice(0, COLS);
}

class FakeXtermCell {
  chars = "";
  width = 1;
  getChars() {
    return this.chars;
  }
  getWidth() {
    return this.width;
  }
}

export function xtermBuffer(rows: Row[]) {
  const line = (y: number) => {
    if (!rows[y]) return undefined;
    const cells = cellsOf(rows[y][0]);
    return {
      length: COLS,
      isWrapped: rows[y][1],
      translateToString(trimRight = false) {
        const visible = cells.filter((c) => c.width > 0);
        // Real xterm trims only cells with no content; a written space is content.
        let end = visible.length;
        if (trimRight) while (end > 0 && !visible[end - 1].chars) end--;
        return visible.slice(0, end).map((c) => c.chars || " ").join("");
      },
      // The real addon reads the cell it passes in, not the return value.
      getCell(x: number, cell = new FakeXtermCell()) {
        Object.assign(cell, cells[x]);
        return cell;
      },
    };
  };
  return { active: { getLine: line, getNullCell: () => new FakeXtermCell() } };
}

/** ghostty-shaped buffer: getCell returns a fresh cell; same cell model. */
export function ghosttyBuffer(rows: Row[]): BufferLike {
  return {
    getLine: (y: number) => {
      if (!rows[y]) return undefined;
      const cells = cellsOf(rows[y][0]);
      return {
        length: COLS,
        isWrapped: rows[y][1],
        getCell: (x: number) => ({ getChars: () => cells[x].chars, getWidth: () => cells[x].width }),
      };
    },
  };
}

export interface Found {
  text: string;
  range: WebLinkRange;
}

const key = (l: Found) => JSON.stringify(l);
const dedupe = (links: Found[]) => [...new Map(links.map((l) => [key(l), l])).values()].sort((a, b) => key(a).localeCompare(key(b)));

/** Every link the real xterm addon finds, in 0-based inclusive coordinates. */
export function xtermLinks(rows: Row[], regex?: RegExp): Found[] {
  const buffer = xtermBuffer(rows);
  let provider!: { provideLinks(y: number, cb: (links: Array<{ text: string; range: { start: { x: number; y: number }; end: { x: number; y: number } } }> | undefined) => void): void };
  new WebLinksAddon(undefined, regex ? { urlRegex: regex } : undefined).activate({
    buffer,
    registerLinkProvider: (p: typeof provider) => {
      provider = p;
      return { dispose() {} };
    },
  } as unknown as XTerm);
  const found: Found[] = [];
  for (let y = 0; y < rows.length; y++) {
    provider.provideLinks(y + 1, (links) => {
      for (const l of links ?? []) {
        // xterm ranges are 1-based; the end column is already inclusive in 1-based terms.
        const end = { x: l.range.end.x - 1, y: l.range.end.y - 1 };
        // A link ending in the last column is reported by xterm as column 0 of the next row: the same cells.
        if (end.x < 0) Object.assign(end, { x: COLS - 1, y: end.y - 1 });
        found.push({ text: l.text, range: { start: { x: l.range.start.x - 1, y: l.range.start.y - 1 }, end } });
      }
    });
  }
  return dedupe(found);
}

export function ghosttyLinks(rows: Row[], regex?: RegExp): Found[] {
  const buffer = ghosttyBuffer(rows);
  const found: Found[] = [];
  for (let y = 0; y < rows.length; y++) found.push(...computeWebLinks(buffer, y, regex));
  return dedupe(found);
}

export const screen = (...top: Row[]): Row[] => [...top, ...Array.from({ length: Math.max(0, 24 - top.length) }, (): Row => ["", false])];
