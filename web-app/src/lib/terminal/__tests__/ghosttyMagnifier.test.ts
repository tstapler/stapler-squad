import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { ghosttyMagnifierContent, magnifierPositionInViewport } from "../ghosttyMagnifier";

/** A buffer of plain strings: row i of `lines`, one char per cell. */
function fakeTerm(lines: string[], opts: { scrollback?: number; viewportY?: number; cols?: number; rows?: number } = {}) {
  const { scrollback = 0, viewportY = 0, cols = 40, rows = 3 } = opts;
  const el = document.createElement("div");
  const canvas = document.createElement("canvas");
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, right: cols * 10, bottom: rows * 20, width: cols * 10, height: rows * 20, x: 0, y: 0, toJSON: () => ({}) });
  el.appendChild(canvas);
  return {
    element: el,
    cols,
    rows,
    renderer: { charWidth: 10, charHeight: 20 },
    getScrollbackLength: () => scrollback,
    getViewportY: () => viewportY,
    buffer: {
      active: {
        getLine: (y: number) =>
          lines[y] === undefined
            ? undefined
            : { length: cols, isWrapped: false, getCell: (x: number) => ({ getChars: () => lines[y][x] ?? "", getWidth: () => 1 }) },
      },
    },
  } as unknown as GhosttyWebTerminal;
}

describe("ghosttyMagnifierContent", () => {
  it("returns the 20-column window around the touched cell with the cursor offset", () => {
    const term = fakeTerm(["abcdefghijklmnopqrstuvwxyz0123456789ABCD"]);
    // x=155 -> col 15, so the window is cols 5..24 and the cursor is at offset 10.
    const got = ghosttyMagnifierContent(term, 155, 5);
    expect(got).toEqual({ text: "fghijklmnopqrstuvwxy", cursorOffset: 10 });
    expect(got?.text.charAt(got.cursorOffset)).toBe("p");
  });

  it("reads the row under the finger on the screen when not scrolled back", () => {
    const term = fakeTerm(["xxxxxxxx", "hello", "zzzzzzzz"]);
    expect(ghosttyMagnifierContent(term, 5, 25)?.text.startsWith("hello")).toBe(true);
  });

  it("offsets into scrollback when the viewport is scrolled back", () => {
    // 2 scrollback rows + 3 screen rows; scrolled back 2 lines, so view row 0 is buffer row 0.
    const term = fakeTerm(["old-0", "old-1", "scr-0", "scr-1", "scr-2"], { scrollback: 2, viewportY: 2 });
    expect(ghosttyMagnifierContent(term, 5, 5)?.text.startsWith("old-0")).toBe(true);
    expect(ghosttyMagnifierContent(term, 5, 45)?.text.startsWith("scr-0")).toBe(true);
  });

  it("clamps a point outside the grid instead of returning nothing", () => {
    const term = fakeTerm(["abc"]);
    expect(ghosttyMagnifierContent(term, -50, -50)?.cursorOffset).toBe(0);
  });

  it("is null when the canvas has no size", () => {
    const term = fakeTerm(["abc"]);
    (term.element?.querySelector("canvas") as HTMLCanvasElement).getBoundingClientRect = () => ({ width: 0, height: 0 }) as DOMRect;
    expect(ghosttyMagnifierContent(term, 5, 5)).toBeNull();
  });
});

describe("magnifierPositionInViewport", () => {
  it("matches the xterm placement when the visual viewport is the layout viewport", () => {
    expect(magnifierPositionInViewport(300, 400, { width: 800, offsetLeft: 0, offsetTop: 0 })).toEqual({ left: 200, top: 312 });
  });

  it("clamps to the visible area when the keyboard pans the visual viewport", () => {
    // Visible area starts 500px down and 100px right; a finger near its left edge keeps the bubble inside it.
    const got = magnifierPositionInViewport(110, 560, { width: 360, offsetLeft: 100, offsetTop: 500 });
    expect(got.left).toBe(108);
    expect(got.top).toBe(508);
  });

  it("keeps the bubble inside a narrow visual viewport's right edge", () => {
    const got = magnifierPositionInViewport(450, 700, { width: 360, offsetLeft: 100, offsetTop: 0 });
    expect(got.left).toBe(100 + 360 - 200 - 8);
  });
});
