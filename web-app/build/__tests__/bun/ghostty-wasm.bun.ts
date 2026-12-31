// Bundles the real ghostty-web through ghosttyWasmPlugin and reports what reached the output and its source map.
import { mkdtempSync, readFileSync, rmSync } from "node:fs";
import os from "node:os";
import path from "node:path";
import { ghosttyWasmPlugin } from "../../plugins/ghostty-wasm";

console.info = console.error; // stdout is for the one JSON object runInBun parses

const out = mkdtempSync(path.join(os.tmpdir(), "ghostty-wasm-"));
try {
  const result = await Bun.build({ entrypoints: ["ghostty-web"], outdir: out, target: "browser", sourcemap: "linked", throw: true, plugins: [ghosttyWasmPlugin()] });
  const map = result.outputs.find((o) => o.path.endsWith(".js.map"));
  const sources = (JSON.parse(readFileSync(map!.path, "utf8")) as { sourcesContent: string[] }).sourcesContent.join("\n");
  console.log(
    JSON.stringify({
      wasm: result.outputs.filter((o) => o.path.endsWith(".wasm")).length,
      imports: [...sources.matchAll(/import __ghosttyVtWasmUrl from ("[^"]*")/g)].map((m) => JSON.parse(m[1]!)),
    }),
  );
} finally {
  rmSync(out, { recursive: true, force: true });
}
