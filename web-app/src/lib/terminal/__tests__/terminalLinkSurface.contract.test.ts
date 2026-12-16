/**
 * Every renderer's TerminalLinkSurface must answer the same cases the same way; see terminalLinkSurface.ts.
 * Fixture: an 80x24 screen drawn at 10x20 px cells, so (col, row) maps to client (col*10+5, row*20+5).
 */
import type { Terminal as GhosttyTerminal } from "ghostty-web";
import type { Terminal as XTerm } from "@xterm/xterm";
import { ghosttyLinkSurface, resetGhosttyLinkWarnings } from "../ghosttyLinkSurface";
import type { TerminalLinkSurface } from "../terminalLinkSurface";
import { xtermLinkSurface } from "../xtermLinkSurface";

const COLS = 80;
const ROWS = 24;
const CELL_W = 10;
const CELL_H = 20;
const rect = { left: 0, top: 0, right: COLS * CELL_W, bottom: ROWS * CELL_H, width: COLS * CELL_W, height: ROWS * CELL_H, x: 0, y: 0, toJSON: () => ({}) };

/** Buffer rows as [text, wrappedFromPrevious]. */
type Row = readonly [string, boolean];

interface Fixture {
  rows: Row[];
  /** Lines scrolled back from the bottom. */
  scrolledBack?: number;
}

function fakeBuffer(rows: Row[], viewportY: number) {
  return {
    length: rows.length,
    viewportY,
    getLine: (y: number) => (rows[y] ? { isWrapped: rows[y][1], translateToString: () => rows[y][0].padEnd(COLS) } : undefined),
  };
}

function xterm({ rows, scrolledBack = 0 }: Fixture): TerminalLinkSurface {
  const element = document.createElement("div");
  const screen = document.createElement("div");
  screen.className = "xterm-screen";
  screen.getBoundingClientRect = () => rect;
  element.appendChild(screen);
  const term = { element, cols: COLS, rows: ROWS, buffer: { active: fakeBuffer(rows, rows.length - ROWS - scrolledBack) } };
  return xtermLinkSurface(term as unknown as XTerm);
}

function ghostty({ rows, scrolledBack = 0 }: Fixture, withDetector = false): TerminalLinkSurface {
  const element = document.createElement("div");
  const canvas = document.createElement("canvas");
  canvas.getBoundingClientRect = () => rect;
  element.appendChild(canvas);
  const scrollback = rows.length - ROWS;
  const buffer = fakeBuffer(rows, scrollback - scrolledBack);
  const term: Record<string, unknown> = {
    element,
    cols: COLS,
    rows: ROWS,
    buffer: { active: buffer },
    getScrollbackLength: () => scrollback,
    getViewportY: () => scrolledBack,
  };
  if (withDetector) {
    term.renderer = { charWidth: CELL_W, charHeight: CELL_H };
    term.linkDetector = {
      getLinkAt: async (col: number, row: number) => {
        const url = detectOnRow(buffer, col, row);
        return url ? { text: url } : undefined;
      },
    };
  }
  return ghosttyLinkSurface(term as unknown as GhosttyTerminal);
}

/** Stands in for ghostty's own single-row detector so the preferred (private) path is exercised too. */
function detectOnRow(buffer: ReturnType<typeof fakeBuffer>, col: number, row: number): string | undefined {
  const text = buffer.getLine(row)?.translateToString() ?? "";
  for (const m of text.matchAll(/https?:\/\/\S+/g)) {
    const url = m[0].replace(/[.,;:]+$/, "");
    const start = m.index ?? 0;
    if (col >= start && col < start + url.length) return url;
  }
  return undefined;
}

const at = (col: number, row: number): [number, number] => [col * CELL_W + 5, row * CELL_H + 5];

const adapters: Array<[string, (f: Fixture) => TerminalLinkSurface]> = [
  ["xterm", xterm],
  ["ghostty (public buffer fallback)", (f) => ghostty(f, false)],
  ["ghostty (private detector)", (f) => ghostty(f, true)],
];

function screenWith(...top: Row[]): Row[] {
  return [...top, ...Array.from({ length: ROWS - top.length }, (): Row => ["", false])];
}

describe.each(adapters)("%s link surface", (_name, make) => {
  beforeEach(() => {
    resetGhosttyLinkWarnings();
    jest.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => jest.restoreAllMocks());

  it("finds the URL under a cell and none beside it", async () => {
    const s = make({ rows: screenWith(["see https://example.com/docs now", false]) });
    expect(await s.linkAt(...at(10, 0))).toBe("https://example.com/docs");
    expect(await s.linkAt(...at(1, 0))).toBeUndefined();
    expect(await s.linkAt(...at(40, 0))).toBeUndefined();
  });

  it("leaves trailing sentence punctuation out of the URL", async () => {
    const s = make({ rows: screenWith(["go to https://example.com/a.", false]) });
    expect(await s.linkAt(...at(10, 0))).toBe("https://example.com/a");
  });

  it("returns undefined outside the screen", async () => {
    const s = make({ rows: screenWith(["https://example.com", false]) });
    expect(await s.linkAt(-50, 5)).toBeUndefined();
    expect(await s.linkAt(5, 9999)).toBeUndefined();
  });

  it("follows the scrolled viewport into scrollback", async () => {
    const rows: Row[] = [["old https://old.example/x line", false], ...screenWith(["recent output", false])];
    const s = make({ rows, scrolledBack: 1 });
    expect(await s.linkAt(...at(8, 0))).toBe("https://old.example/x");
  });
});

describe.each(adapters.filter(([name]) => !name.includes("private")))("%s link surface (wrapped URLs)", (_name, make) => {
  beforeEach(() => {
    resetGhosttyLinkWarnings();
    jest.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => jest.restoreAllMocks());

  it("resolves a soft-wrapped URL from either of its rows", async () => {
    const first = "x".repeat(COLS - 25) + " https://example.com/very"; // exactly COLS wide
    const rows = screenWith([first, false], ["long/path/continues", true]);
    const s = make({ rows });
    expect(await s.linkAt(...at(COLS - 5, 0))).toBe("https://example.com/verylong/path/continues");
    expect(await s.linkAt(...at(3, 1))).toBe("https://example.com/verylong/path/continues");
  });

  it("does not join rows that are separate lines", async () => {
    const rows = screenWith(["https://example.com/a", false], ["b", false]);
    expect(await make({ rows }).linkAt(...at(3, 0))).toBe("https://example.com/a");
  });

  it("never resolves a non-http(s) URL", async () => {
    const rows = screenWith(["javascript:alert(1) data:text/html,x file:///etc/passwd", false]);
    const s = make({ rows });
    for (const col of [3, 20, 40]) expect(await s.linkAt(...at(col, 0))).toBeUndefined();
  });
});

describe("ghostty link surface degradation", () => {
  beforeEach(() => resetGhosttyLinkWarnings());
  afterEach(() => jest.restoreAllMocks());

  it("falls back to the buffer and warns once when the private detector disappears", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = ghostty({ rows: screenWith(["https://example.com", false]) }, false);
    expect(await s.linkAt(...at(3, 0))).toBe("https://example.com");
    expect(await s.linkAt(...at(3, 0))).toBe("https://example.com");
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0][0]).toContain("linkDetector");
  });

  it("falls back to the buffer when the detector throws", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const rows = screenWith(["https://example.com", false]);
    const broken = ghosttyLinkSurface({
      element: (() => {
        const el = document.createElement("div");
        const c = document.createElement("canvas");
        c.getBoundingClientRect = () => rect;
        el.appendChild(c);
        return el;
      })(),
      cols: COLS,
      rows: ROWS,
      buffer: { active: fakeBuffer(rows, 0) },
      getScrollbackLength: () => 0,
      getViewportY: () => 0,
      linkDetector: { getLinkAt: async () => Promise.reject(new Error("boom")) },
    } as unknown as GhosttyTerminal);
    expect(await broken.linkAt(...at(3, 0))).toBe("https://example.com");
    expect(warn.mock.calls.some((c) => String(c[0]).includes("threw"))).toBe(true);
  });

  it("drops an OSC 8 link whose scheme is not http(s)", async () => {
    const el = document.createElement("div");
    const c = document.createElement("canvas");
    c.getBoundingClientRect = () => rect;
    el.appendChild(c);
    const s = ghosttyLinkSurface({
      element: el,
      cols: COLS,
      rows: ROWS,
      getScrollbackLength: () => 0,
      getViewportY: () => 0,
      renderer: { charWidth: CELL_W, charHeight: CELL_H },
      linkDetector: { getLinkAt: async () => ({ text: "javascript:alert(1)" }) },
    } as unknown as GhosttyTerminal);
    expect(await s.linkAt(...at(3, 0))).toBeUndefined();
  });
});
