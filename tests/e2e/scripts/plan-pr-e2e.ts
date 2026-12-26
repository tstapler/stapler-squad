// Spec list for the single `e2e` job in .github/workflows/bazel-e2e.yml (ci-cutover-plan.md S8a): the specs
// select-specs.ts targets, plus the safety net, plus a rotating fifth of the suite (shard-assign.ts --raw),
// plus the Axe gate when the UI changed. The rotation is what gets trimmed when the run would not fit.
//
//   bun scripts/plan-pr-e2e.ts --specs specs.txt --selection selection.json --changed-file changed.txt --rotation rot.txt
//       selection.json is select-specs.ts's output; JSON on stdout. Exits non-zero if no spec is selected.
import * as fs from "fs";
import { SAFETY_NET_SPECS, expandGlobs, select, type Selection } from "./select-specs";
import { forThemeSubset, type Timings } from "./shard-assign";

export const AXE_SPEC = "accessibility.spec.ts";
/** Every path ux-analysis.yml triggers on (its push paths), since Axe now runs only here on PRs. */
export const AXE_PATHS =
  /^(web-app\/(src|build|patches)\/|web-app\/(package\.json|bun\.lock|index\.html|bunfig\.toml)$|server\/web\/|server\/middleware\/(static|auth)\.go$|Makefile$)/;
export const WORKERS = 3;
/** Kept under run-ci-shard.sh's first-pass limit (2040 s), with room for serial specs the estimate divides by WORKERS. */
export const MAX_ESTIMATED_S = 30 * 60;

export interface Plan {
  specs: string[];
  /** Rotation specs dropped to fit MAX_ESTIMATED_S. */
  trimmed: number;
  /** Wall-clock estimate: recorded spec seconds / WORKERS. */
  estimatedSeconds: number;
}

export function plan(selection: Pick<Selection, "mode" | "specs">, changed: string[], allSpecs: string[], rotation: string[], timings: Timings): Plan {
  if (selection.mode === "none") return { specs: [], trimmed: 0, estimatedSeconds: 0 };
  const files = changed.map((f) => f.trim()).filter(Boolean);
  const known = new Set(allSpecs);
  const required = new Set<string>(selection.specs);
  // Mode "all" lists no specs, so recover what each file targets on its own (changed specs, leaf rules).
  for (const f of files) for (const s of select([f], allSpecs).specs) required.add(s);
  for (const s of expandGlobs(SAFETY_NET_SPECS, allSpecs)) required.add(s);
  // An unknown change list counts as touching the UI.
  if (files.length === 0 || files.some((f) => AXE_PATHS.test(f))) required.add(AXE_SPEC);

  const usable = (s: string) => known.has(s) && /^[A-Za-z0-9._/-]+$/.test(s);
  const kept = [...required].filter(usable);
  const extra = [...new Set(rotation.map((s) => s.trim()))].filter((s) => usable(s) && !required.has(s));

  const values = Object.values(timings.specSeconds).sort((a, b) => a - b);
  const median = values.length ? values[Math.floor(values.length / 2)] : 1;
  const cost = (s: string) => timings.specSeconds[s] ?? median;
  let load = [...kept, ...extra].reduce((n, s) => n + cost(s), 0);
  // Most expensive first, so the fewest specs are lost.
  extra.sort((a, b) => cost(b) - cost(a) || a.localeCompare(b));
  let trimmed = 0;
  while (load / WORKERS > MAX_ESTIMATED_S && trimmed < extra.length) load -= cost(extra[trimmed++]);

  return { specs: [...kept, ...extra.slice(trimmed)].sort(), trimmed, estimatedSeconds: Math.round(load / WORKERS) };
}

function main(argv: string[]): number {
  const arg = (k: string): string => {
    const v = argv.includes(k) ? argv[argv.indexOf(k) + 1] : undefined;
    if (v === undefined) throw new Error(`missing ${k}`);
    return v;
  };
  const lines = (f: string) => fs.readFileSync(f, "utf8").split("\n").map((s) => s.trim()).filter(Boolean);
  const selection = JSON.parse(fs.readFileSync(arg("--selection"), "utf8")) as Selection;
  const timings = forThemeSubset(JSON.parse(fs.readFileSync(`${__dirname}/../shard-timings.json`, "utf8")) as Timings, process.env.MC1_THEMES);
  const rotation = lines(arg("--rotation"));
  if (selection.mode !== "none" && rotation.length === 0) {
    console.error("::error::plan-pr-e2e: the rotation fifth is empty");
    return 1;
  }
  const result = plan(selection, lines(arg("--changed-file")), lines(arg("--specs")), rotation, timings);
  if (selection.mode !== "none" && result.specs.length === 0) {
    console.error(`::error::plan-pr-e2e: mode ${selection.mode} selected no specs`);
    return 1;
  }
  console.log(JSON.stringify(result));
  return 0;
}

if (require.main === module) process.exit(main(process.argv));
