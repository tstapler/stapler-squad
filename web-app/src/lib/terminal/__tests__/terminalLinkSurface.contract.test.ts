/**
 * Every renderer's TerminalLinkSurface must answer the same cases the same way; see terminalLinkSurface.ts.
 * Fixture: an 80x24 screen drawn at 10x20 px cells, so (col, row) maps to client (col*10+5, row*20+5).
 */
import type { Terminal as GhosttyTerminal } from "ghostty-web";
import type { Terminal as XTerm } from "@xterm/xterm";
import { ghosttyLinkSurface, resetGhosttyLinkWarnings } from "../ghosttyLinkSurface";
import { urlInBufferAt, type TerminalLinkSurface } from "../terminalLinkSurface";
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

/** A "\0" in a row's text is a never-written cell: ghostty's translateToString drops it, getCell reports no chars. */
function fakeBuffer(rows: Row[], viewportY: number) {
  return {
    length: rows.length,
    viewportY,
    getLine: (y: number) => {
      if (!rows[y]) return undefined;
      const cells = rows[y][0].padEnd(COLS);
      return {
        isWrapped: rows[y][1],
        length: COLS,
        getCell: (x: number) => ({ getChars: () => (cells[x] === "\0" ? "" : cells[x]) }),
        translateToString: (trim = false) => (trim ? cells.trimEnd() : cells).replaceAll("\0", ""),
      };
    },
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
  const line = buffer.getLine(row);
  const text = line ? Array.from({ length: COLS }, (_, x) => line.getCell(x).getChars() || " ").join("") : "";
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

  it("keeps columns aligned after never-written cells", async () => {
    const s = make({ rows: screenWith(["\0".repeat(10) + "https://example.com/x", false]) });
    expect(await s.linkAt(...at(28, 0))).toBe("https://example.com/x");
    expect(await s.linkAt(...at(5, 0))).toBeUndefined();
  });

  it("follows a viewport scrolled partway into scrollback", async () => {
    const rows: Row[] = [["zero", false], ["one", false], ["two https://mid.example/x tail", false], ...screenWith(["recent", false])];
    const s = make({ rows, scrolledBack: 1 }); // view row 0 is buffer row 2
    expect(await s.linkAt(...at(8, 0))).toBe("https://mid.example/x");
  });

  it("returns undefined at the right edge of the grid and for a zero-size canvas", async () => {
    const s = make({ rows: screenWith(["x".repeat(COLS - 25) + "https://example.com/aaaaa", false]) });
    expect(await s.linkAt(COLS * CELL_W + 1, 5)).toBeUndefined();
    expect(await s.linkAt(...at(COLS - 1, 0))).toBe("https://example.com/aaaaa");
  });

  it("follows the scrolled viewport into scrollback", async () => {
    const rows: Row[] = [["old https://old.example/x line", false], ...screenWith(["recent output", false])];
    const s = make({ rows, scrolledBack: 1 });
    expect(await s.linkAt(...at(8, 0))).toBe("https://old.example/x");
  });
});

describe.each(adapters)("%s link surface (wrapped URLs)", (_name, make) => {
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
    const full = "x".repeat(COLS - 21) + "https://example.com/a"; // fills every column, so a missing wrap check would glue "path" on
    const rows = screenWith([full, false], ["path/more", false]);
    expect(await make({ rows }).linkAt(...at(COLS - 3, 0))).toBe("https://example.com/a");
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

  function surfaceWith(rows: Row[], extra: Record<string, unknown>) {
    const el = document.createElement("div");
    const c = document.createElement("canvas");
    c.getBoundingClientRect = () => rect;
    el.appendChild(c);
    return ghosttyLinkSurface({
      element: el,
      cols: COLS,
      rows: ROWS,
      buffer: { active: fakeBuffer(rows, 0) },
      getScrollbackLength: () => 0,
      getViewportY: () => 0,
      ...extra,
    } as unknown as GhosttyTerminal);
  }

  it("resolves plain URLs from the public buffer without the private detector, and stays quiet", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = surfaceWith(screenWith(["https://example.com", false]), {});
    expect(await s.linkAt(...at(3, 0))).toBe("https://example.com");
    expect(warn).not.toHaveBeenCalled();
  });

  it("warns once when the private detector is gone and the buffer holds no URL (OSC 8 cannot resolve)", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = surfaceWith(screenWith(["click here", false]), {});
    expect(await s.linkAt(...at(3, 0))).toBeUndefined();
    expect(await s.linkAt(...at(3, 0))).toBeUndefined();
    expect(warn).toHaveBeenCalledTimes(1);
    expect(warn.mock.calls[0][0]).toContain("linkDetector");
  });

  it("warns and resolves undefined when the detector throws", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = surfaceWith(screenWith(["click here", false]), { linkDetector: { getLinkAt: async () => Promise.reject(new Error("boom")) } });
    expect(await s.linkAt(...at(3, 0))).toBeUndefined();
    expect(warn.mock.calls.some((c) => String(c[0]).includes("threw"))).toBe(true);
  });

  it("resolves an OSC 8 link whose text is not a URL through the detector", async () => {
    const s = surfaceWith(screenWith(["click here", false]), { linkDetector: { getLinkAt: async () => ({ text: "https://osc8.example/x" }) } });
    expect(await s.linkAt(...at(3, 0))).toBe("https://osc8.example/x");
  });

  it("drops an OSC 8 link whose scheme is not http(s)", async () => {
    const s = surfaceWith(screenWith(["click here", false]), { linkDetector: { getLinkAt: async () => ({ text: "javascript:alert(1)" }) } });
    expect(await s.linkAt(...at(3, 0))).toBeUndefined();
  });
});

describe("urlInBufferAt", () => {
  const buffer = fakeBuffer(screenWith(["https://example.com", false]), 0);

  it.each([[-1, 0], [0, -1], [0, ROWS]])("returns undefined for col %i row %i out of range", (col, row) => {
    expect(urlInBufferAt(buffer, col, row)).toBeUndefined();
  });

  it("stops joining after the wrapped-row cap, so a pathological line cannot be scanned whole", () => {
    const rows: Row[] = [["https://example.com/" + "b".repeat(COLS - 20), false], ...Array.from({ length: 100 }, (): Row => ["a".repeat(COLS), true])];
    const b = fakeBuffer(rows, 0);
    const url = urlInBufferAt(b, 3, 0) ?? "";
    expect(url.length).toBeLessThanOrEqual(64 * COLS);
    expect(url.length).toBeGreaterThan(60 * COLS); // joined up to the cap, not cut at the first row
    expect(url.startsWith("https://example.com/")).toBe(true);
    expect(urlInBufferAt(b, 3, 90)).toBeUndefined(); // beyond the cap from the first row: its own walk-back stops first
  });
});

describe("ghostty link surface geometry", () => {
  afterEach(() => jest.restoreAllMocks());

  function surface(extra: Record<string, unknown>, rows: Row[] = screenWith(["https://example.com", false])) {
    const el = document.createElement("div");
    const c = document.createElement("canvas");
    c.getBoundingClientRect = () => rect;
    el.appendChild(c);
    return ghosttyLinkSurface({
      element: el,
      cols: COLS,
      rows: ROWS,
      buffer: { active: fakeBuffer(rows, 0) },
      getScrollbackLength: () => 0,
      getViewportY: () => 0,
      ...extra,
    } as unknown as GhosttyTerminal);
  }

  it("uses the renderer's own cell metrics when present", async () => {
    // Renderer cells are 2x the rect-derived size, so x=45 is col 2 (inside the URL) with them but col 4 without; both hit,
    // while x=300 is col 15 with them (past the 19-char URL's... still inside) and col 30 without (outside).
    const wide = surface({ renderer: { charWidth: 20, charHeight: 20 } });
    expect(await wide.linkAt(300, 5)).toBe("https://example.com");
    const plain = surface({});
    expect(await plain.linkAt(300, 5)).toBeUndefined();
  });

  it("resolves nothing for a zero-size canvas or a point outside the grid", async () => {
    const el = document.createElement("div");
    const c = document.createElement("canvas");
    c.getBoundingClientRect = () => ({ ...rect, width: 0, height: 0 });
    el.appendChild(c);
    const empty = ghosttyLinkSurface({ element: el, cols: COLS, rows: ROWS } as unknown as GhosttyTerminal);
    expect(await empty.linkAt(5, 5)).toBeUndefined();
    expect(await surface({}).linkAt(COLS * CELL_W + 1, 5)).toBeUndefined();
  });
});
