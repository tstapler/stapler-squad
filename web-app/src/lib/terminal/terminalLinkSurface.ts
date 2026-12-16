/**
 * The one definition of "which link is under this point". Ghostty taps resolve through its adapter; xterm taps
 * still go through @xterm/addon-web-links, so the xterm adapter is the reference the suite holds ghostty to.
 *
 * The cross-renderer suite in __tests__/terminalLinkSurface.contract.test.ts runs the same cases against both
 * adapters, so ghostty cannot drift from what xterm's detector resolves (ghostty once shipped with no touch links).
 *
 * Contract:
 *  - `linkAt` takes viewport client coordinates and resolves the http(s) URL covering that cell, or undefined.
 *  - Trailing sentence punctuation and unbalanced closing brackets are not part of the URL.
 *  - A URL soft-wrapped over several rows is one link from any of its rows.
 *  - It never throws and never resolves a non-http(s) URL; failures resolve undefined.
 */
import { urlAtOffset } from "./selectionLinks";

export interface TerminalLinkSurface {
  linkAt(clientX: number, clientY: number): Promise<string | undefined>;
}

/** The slice of an xterm/ghostty buffer line the scan needs. */
export interface LinkBufferLine {
  readonly isWrapped: boolean;
  readonly length?: number;
  getCell?(x: number): { getChars(): string } | undefined;
  translateToString(trimRight?: boolean): string;
}

/**
 * One character per column. ghostty's translateToString drops never-written cells and wide-glyph tails, which
 * would shift every later column, so build the row cell by cell when the line exposes cells.
 */
function rowText(line: LinkBufferLine): string {
  if (!line.getCell || !line.length) return line.translateToString(false);
  let text = "";
  for (let x = 0; x < line.length; x++) text += line.getCell(x)?.getChars() || " ";
  return text;
}

export interface LinkBuffer {
  readonly length: number;
  getLine(y: number): LinkBufferLine | undefined;
}

/** A logical line wrapped over more rows than this is not a URL worth scanning. */
const MAX_WRAPPED_ROWS = 64;

/**
 * The URL under (col, row), where row indexes the whole buffer (0 = top of scrollback). Soft-wrapped rows
 * join into one logical line. Rows are read cell by cell when the line exposes cells, so blank and wide-glyph
 * cells keep their column; a line without cells falls back to translateToString (one character per cell assumed).
 */
export function urlInBufferAt(buffer: LinkBuffer, col: number, row: number): string | undefined {
  if (row < 0 || col < 0 || row >= buffer.length) return undefined;
  let first = row;
  while (first > 0 && row - first < MAX_WRAPPED_ROWS && buffer.getLine(first)?.isWrapped) first--;
  let text = "";
  let offset = -1;
  for (let y = first; y < buffer.length && y - first < MAX_WRAPPED_ROWS; y++) {
    const line = buffer.getLine(y);
    if (!line || (y > first && !line.isWrapped)) break;
    if (y === row) offset = text.length + col;
    text += rowText(line);
  }
  return offset < 0 ? undefined : urlAtOffset(text, offset);
}
