/**
 * The one definition of "which link is under this point", shared by the xterm and ghostty renderers.
 *
 * Both renderers adapt to `TerminalLinkSurface`; the cross-renderer suite in
 * __tests__/terminalLinkSurface.contract.test.ts runs the same cases against each adapter, so a renderer
 * swap cannot silently change what a tap opens (ghostty once shipped with no touch links at all).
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
  translateToString(trimRight?: boolean): string;
}

export interface LinkBuffer {
  readonly length: number;
  getLine(y: number): LinkBufferLine | undefined;
}

/** A logical line wrapped over more rows than this is not a URL worth scanning. */
const MAX_WRAPPED_ROWS = 64;

/**
 * The URL under (col, row), where row indexes the whole buffer (0 = top of scrollback). Soft-wrapped rows
 * join into one logical line. Column offsets assume one string character per cell, so a wide glyph earlier
 * on the logical line shifts the match by one column; the renderers' own detectors handle that case.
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
    text += line.translateToString(false);
  }
  return offset < 0 ? undefined : urlAtOffset(text, offset);
}
