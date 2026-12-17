import type { Terminal as GhosttyTerminal } from "ghostty-web";
import { ghosttyLinkSurface, guardGhosttyLinkActivation, resetGhosttyLinkWarnings } from "../ghosttyLinkSurface";
import { OWN_LINK } from "../ghosttyWebLinks";
import { COLS, ghosttyBuffer, screen, type Row } from "./webLinksHarness";

const ROWS = 24;
const CELL_W = 10;
const CELL_H = 20;
const rect = { left: 0, top: 0, right: COLS * CELL_W, bottom: ROWS * CELL_H, width: COLS * CELL_W, height: ROWS * CELL_H, x: 0, y: 0, toJSON: () => ({}) };
const at = (col: number, row: number): [number, number] => [col * CELL_W + 5, row * CELL_H + 5];

function surface(rows: Row[], opts: { scrolledBack?: number; detect?: (col: number, row: number) => Promise<{ text: string } | undefined> } = {}) {
  const element = document.createElement("div");
  const canvas = document.createElement("canvas");
  canvas.getBoundingClientRect = () => rect;
  element.appendChild(canvas);
  const scrollback = rows.length - ROWS;
  const term: Record<string, unknown> = {
    element,
    cols: COLS,
    rows: ROWS,
    buffer: { active: ghosttyBuffer(rows) },
    getScrollbackLength: () => scrollback,
    getViewportY: () => opts.scrolledBack ?? 0,
  };
  if (opts.detect) term.linkDetector = { getLinkAt: opts.detect };
  return ghosttyLinkSurface(term as unknown as GhosttyTerminal);
}

describe("ghosttyLinkSurface.linkAt", () => {
  beforeEach(() => {
    resetGhosttyLinkWarnings();
    jest.spyOn(console, "warn").mockImplementation(() => {});
  });
  afterEach(() => jest.restoreAllMocks());

  it("finds the URL under a cell and none beside it", async () => {
    const s = surface(screen(["see https://example.com/docs now", false]));
    expect(await s.linkAt(...at(10, 0))).toBe("https://example.com/docs");
    expect(await s.linkAt(...at(1, 0))).toBeUndefined();
    expect(await s.linkAt(...at(40, 0))).toBeUndefined();
  });

  it("joins a wrapped URL from either row", async () => {
    const s = surface(screen(["x".repeat(COLS - 25) + " https://example.com/very", false], ["long/path", true]));
    expect(await s.linkAt(...at(COLS - 5, 0))).toBe("https://example.com/very" + "long/path");
    expect(await s.linkAt(...at(2, 1))).toBe("https://example.com/very" + "long/path");
  });

  it("maps a scrolled-back viewport onto scrollback rows", async () => {
    const rows = [["https://old.example/a", false] as Row, ...screen(["https://new.example/b", false])];
    // 25 buffer rows: 1 scrollback + 24 screen. Scrolled back 1 line, viewport row 0 is the scrollback row.
    const s = surface(rows, { scrolledBack: 1 });
    expect(await s.linkAt(...at(3, 0))).toBe("https://old.example/a");
    expect(await s.linkAt(...at(3, 1))).toBe("https://new.example/b");
  });

  it("ignores points outside the grid, including the right-edge column", async () => {
    const s = surface(screen(["https://example.com/" + "a".repeat(COLS - 20), false]));
    expect(await s.linkAt(COLS * CELL_W + 1, 5)).toBeUndefined();
    expect(await s.linkAt(-1, 5)).toBeUndefined();
    expect(await s.linkAt(5, ROWS * CELL_H + 1)).toBeUndefined();
    expect(await s.linkAt(...at(COLS - 1, 0))).toBe("https://example.com/" + "a".repeat(COLS - 20));
  });

  it("returns undefined for a zero-size canvas", async () => {
    const s = surface(screen(["https://example.com/a", false]));
    (rect as { width: number }).width = 0;
    try {
      expect(await s.linkAt(...at(3, 0))).toBeUndefined();
    } finally {
      (rect as { width: number }).width = COLS * CELL_W;
    }
  });

  it("falls back to an OSC 8 hit only when it is http(s)", async () => {
    const detect = jest.fn(async (_c: number, _r: number) => ({ text: "https://osc8.example/x" }));
    const s = surface(screen(["click here", false]), { detect });
    expect(await s.linkAt(...at(2, 0))).toBe("https://osc8.example/x");
    detect.mockResolvedValue({ text: "javascript:alert(1)" });
    expect(await s.linkAt(...at(2, 0))).toBeUndefined();
    detect.mockResolvedValue({ text: "file:///etc/passwd" });
    expect(await s.linkAt(...at(2, 0))).toBeUndefined();
  });

  it("prefers the text scan and does not consult the private detector for plain URLs", async () => {
    const detect = jest.fn(async () => undefined);
    const s = surface(screen(["https://example.com/a", false]), { detect });
    expect(await s.linkAt(...at(3, 0))).toBe("https://example.com/a");
    expect(detect).not.toHaveBeenCalled();
  });

  it("survives a throwing detector and warns once", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = surface(screen(["click here", false]), {
      detect: async () => {
        throw new Error("boom");
      },
    });
    expect(await s.linkAt(...at(2, 0))).toBeUndefined();
    expect(await s.linkAt(...at(2, 0))).toBeUndefined();
    expect(warn).toHaveBeenCalledTimes(1);
  });

  it("warns once and returns undefined when the private detector is gone", async () => {
    const warn = jest.spyOn(console, "warn").mockImplementation(() => {});
    const s = surface(screen(["click here", false]));
    expect(await s.linkAt(...at(2, 0))).toBeUndefined();
    await s.linkAt(...at(2, 0));
    expect(warn).toHaveBeenCalledTimes(1);
  });
});

describe("guardGhosttyLinkActivation with addon links", () => {
  it("returns a link tagged OWN_LINK unchanged, same object and untouched activate", async () => {
    const activate = jest.fn();
    const own = { text: "ftp://custom.example/x", [OWN_LINK]: true, activate };
    const term = { linkDetector: { getLinkAt: jest.fn(async () => own) } } as unknown as GhosttyTerminal;
    guardGhosttyLinkActivation(term);
    const got = await (term as unknown as { linkDetector: { getLinkAt(c: number, r: number): Promise<typeof own> } }).linkDetector.getLinkAt(1, 1);
    expect(got).toBe(own);
    got.activate();
    expect(activate).toHaveBeenCalledTimes(1);
  });

  it("returns the same wrapper for the same OSC 8 link so ghostty's hover identity is stable", async () => {
    const osc = { text: "https://example.com/x", activate: jest.fn() };
    const term = { linkDetector: { getLinkAt: jest.fn(async () => osc) } } as unknown as GhosttyTerminal;
    guardGhosttyLinkActivation(term);
    const d = (term as unknown as { linkDetector: { getLinkAt(c: number, r: number): Promise<unknown> } }).linkDetector;
    expect(await d.getLinkAt(1, 1)).toBe(await d.getLinkAt(1, 1));
  });
});
