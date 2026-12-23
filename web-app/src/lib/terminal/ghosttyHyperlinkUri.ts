/**
 * ghostty-web 0.4.0's `WasmTerminal.getHyperlinkUri` is a stub that returns null, so OSC 8 links (a label such as
 * "#1334" over a hidden URL) are never detected. Our own ghostty-vt.wasm exports `ghostty_terminal_get_hyperlink_uri`
 * (tstapler/ghostty `ssq/osc8-hyperlink-uri`); this installs a getter that calls it. Against the stock wasm the export
 * is absent, so the stub stays and nothing changes.
 */
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";

export const HYPERLINK_URI_EXPORT = "ghostty_terminal_get_hyperlink_uri";
const INITIAL_BUFFER = 256;

interface WasmExports {
  memory: WebAssembly.Memory;
  ghostty_wasm_alloc_u8_array(len: number): number;
  ghostty_wasm_free_u8_array(ptr: number, len: number): void;
  [HYPERLINK_URI_EXPORT]?: (handle: number, id: number, buf: number, len: number) => number;
}

interface WasmTerminalLike {
  exports: WasmExports;
  handle: number;
  getHyperlinkUri(id: number): string | null;
}

/** Whether the wasm behind `term` exports the URI accessor. */
export function hasHyperlinkUriExport(term: GhosttyWebTerminal): boolean {
  const wasm = (term as unknown as { wasmTerm?: WasmTerminalLike }).wasmTerm;
  return typeof wasm?.exports?.[HYPERLINK_URI_EXPORT] === "function";
}

/** Replaces the stub on `term.wasmTerm`. Returns whether the accessor was installed. */
export function installHyperlinkUri(term: GhosttyWebTerminal): boolean {
  const wasm = (term as unknown as { wasmTerm?: WasmTerminalLike }).wasmTerm;
  const read = wasm?.exports?.[HYPERLINK_URI_EXPORT];
  if (!wasm || typeof read !== "function") return false;
  const mod = wasm.exports; // not `exports`: that name is the CommonJS module object after transpilation
  let size = INITIAL_BUFFER;
  let ptr = mod.ghostty_wasm_alloc_u8_array(size);
  const decoder = new TextDecoder();

  wasm.getHyperlinkUri = (id: number): string | null => {
    if (!ptr) return null;
    let n = read(wasm.handle, id, ptr, size);
    if (n < 0) return null;
    if (n > size) {
      // The export reports the full length but copies at most `size` bytes: grow once and read again.
      mod.ghostty_wasm_free_u8_array(ptr, size);
      size = n;
      ptr = mod.ghostty_wasm_alloc_u8_array(size);
      if (!ptr) return null;
      n = read(wasm.handle, id, ptr, size);
      if (n < 0 || n > size) return null;
    }
    // Memory may have grown (and detached its old buffer) since the last call, so view it fresh.
    return decoder.decode(new Uint8Array(mod.memory.buffer, ptr, n));
  };
  return true;
}
