/** @jest-environment node */
import type { Ghostty } from "ghostty-web";
import { TerminalStreamManager, type ITerminal } from "../../TerminalStreamManager";
import { loadGhostty, renderGhostty, renderXterm, type RenderOptions } from "./harness";

const E = "\x1b";
const OPTS: RenderOptions = { cols: 60, rows: 8 };

let ghostty: Ghostty;
beforeAll(async () => {
  ghostty = await loadGhostty();
});

/** What the pipeline (TerminalStreamManager) hands to the terminal for a stream arriving `gapMs` apart. */
function throughPipeline(chunks: readonly string[], gapMs: number): string[] {
  jest.useFakeTimers();
  try {
    const written: string[] = [];
    const term = {
      rows: OPTS.rows,
      cols: OPTS.cols,
      write: (d: string | Uint8Array, cb?: () => void) => {
        written.push(typeof d === "string" ? d : new TextDecoder().decode(d));
        cb?.();
      },
      clear: () => {},
      refresh: () => {},
      scrollToBottom: () => {},
      buffer: { active: { cursorY: 0, viewportY: 0, length: 0 }, normal: { length: 0 } },
    } as ITerminal;
    const m = new TerminalStreamManager(term, () => {});
    for (const c of chunks) {
      m.write(c);
      jest.advanceTimersByTime(gapMs);
    }
    jest.advanceTimersByTime(100);
    m.cleanup();
    return written;
  } finally {
    jest.useRealTimers();
  }
}

// A differential TUI repaint: frame A updates two rows, frame B (same cursor-up count) only the
// row that changed again, relying on frame A having been applied.
const screen = "head\r\nspinner x\r\nfooter 1\r\n";
const frameA = `${E}[2A${E}[2Kspinner y${E}[1B\r${E}[2Kfooter 2${E}[1B\r`;
const frameB = `${E}[2A${E}[2Kspinner z${E}[2B\r`;
const stream = [screen, frameA, frameB];

describe("write pipeline fidelity (what reaches the renderer == what the PTY sent)", () => {
  it("delivers every byte of a burst of same-region redraw frames", () => {
    expect(throughPipeline(stream, 5).join("")).toBe(stream.join(""));
  });

  it("renders identically to the raw stream in xterm.js and ghostty-web", async () => {
    const piped = throughPipeline(stream, 5);
    expect((await renderXterm(piped, OPTS)).rows).toEqual((await renderXterm(stream, OPTS)).rows);
    expect(renderGhostty(ghostty, piped, OPTS).rows).toEqual(renderGhostty(ghostty, stream, OPTS).rows);
  });
});
