/**
 * @jest-environment node
 *
 * Needs our own wasm: `GHOSTTY_WASM_PATH=<ghostty-vt.wasm> bunx jest ghosttyHyperlinkUri`. Without it (the stock wasm's
 * getHyperlinkUri is a stub) the real-wasm cases are skipped; the shim's fallback case always runs.
 */
import { hasHyperlinkUriExport, installHyperlinkUri } from "../ghosttyHyperlinkUri";
import { loadGhostty } from "./differential/harness";

const ESC = "\x1b";
const link = (uri: string, label: string) => `${ESC}]8;;${uri}${ESC}\\${label}${ESC}]8;;${ESC}\\`;
const ownWasm = !!process.env.GHOSTTY_WASM_PATH;
const real = ownWasm ? it : it.skip;

async function termWith(output: string, rows = 3) {
  const ghostty = await loadGhostty();
  const wasmTerm = ghostty.createTerminal(40, rows, { scrollbackLimit: 100 });
  wasmTerm.write(output);
  wasmTerm.update();
  return { wasmTerm, term: { wasmTerm } as never };
}

it("leaves the stub in place when the wasm has no accessor", async () => {
  const ghostty = await loadGhostty();
  const wasmTerm = ghostty.createTerminal(10, 2, {});
  const fake = { wasmTerm: { ...wasmTerm, exports: {}, handle: 0, getHyperlinkUri: () => null } } as never;
  expect(hasHyperlinkUriExport(fake)).toBe(false);
  expect(installHyperlinkUri(fake)).toBe(false);
});

describe("OSC 8 URIs through our own ghostty-vt.wasm", () => {
  real("returns the URI behind a collapsed '#1334' label", async () => {
    const uri = "https://github.com/tstapler/stapler-squad/pull/1334";
    const { wasmTerm, term } = await termWith(`PR ${link(uri, "#1334")} merged`);
    expect(wasmTerm.getHyperlinkUri(1)).toBeNull(); // stock stub before the shim
    expect(installHyperlinkUri(term)).toBe(true);
    const cells = wasmTerm.getLine(0) ?? [];
    const id = cells[3].hyperlink_id;
    expect(id).toBeGreaterThan(0);
    expect(cells[8].hyperlink_id).toBe(0);
    expect(wasmTerm.getHyperlinkUri(id)).toBe(uri);
    expect(wasmTerm.getHyperlinkUri(0)).toBeNull();
    expect(wasmTerm.getHyperlinkUri(60000)).toBeNull();
  });

  real("gives different links different ids, and a long URI round-trips past the initial buffer (ghostty caps OSC 8 near 2 KB)", async () => {
    const long = `https://example.com/${"x".repeat(1500)}`;
    const { wasmTerm, term } = await termWith(`${link("https://a.example/1", "A")} ${link(long, "B")}`);
    installHyperlinkUri(term);
    const cells = wasmTerm.getLine(0) ?? [];
    const [a, b] = [cells[0].hyperlink_id, cells[2].hyperlink_id];
    expect(a).not.toBe(b);
    expect(wasmTerm.getHyperlinkUri(a)).toBe("https://a.example/1");
    expect(wasmTerm.getHyperlinkUri(b)).toBe(long);
  });

  real("keeps working for a link scrolled into history", async () => {
    const uri = "https://github.com/o/r/pull/9";
    const { wasmTerm, term } = await termWith(`${link(uri, "#9")}${"\r\nfiller".repeat(8)}`);
    installHyperlinkUri(term);
    expect(wasmTerm.getScrollbackLength()).toBeGreaterThan(0);
    const id = (wasmTerm.getScrollbackLine(0) ?? [])[0].hyperlink_id;
    expect(wasmTerm.getHyperlinkUri(id)).toBe(uri);
  });
});
