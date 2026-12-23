import * as fs from "fs";
import * as path from "path";
import { AXE_SPEC, MAX_ESTIMATED_S, WORKERS, plan } from "../scripts/plan-pr-e2e";
import { select } from "../scripts/select-specs";

const specs = ["smoke.spec.ts", "route-smoke.spec.ts", AXE_SPEC, "alias.spec.ts", "insights.spec.ts", "big-a.spec.ts", "big-b.spec.ts"];
const timings = { specSeconds: Object.fromEntries(specs.map((s) => [s, 10])) };
const run = (changed: string[], rotation: string[] = ["big-a.spec.ts"], t = timings) => plan(select(changed, specs), changed, specs, rotation, t);

describe("plan-pr-e2e", () => {
  test("PP1: every web-app/src file that can affect e2e brings the Axe spec", () => {
    const root = path.join(__dirname, "../../..");
    const real: string[] = [];
    const walk = (d: string) => {
      for (const e of fs.readdirSync(path.join(root, d), { withFileTypes: true })) {
        if (e.isDirectory()) walk(`${d}/${e.name}`);
        else real.push(`${d}/${e.name}`);
      }
    };
    walk("web-app/src");
    const relevant = real.filter((f) => select([f], specs).mode !== "none");
    expect(relevant.length).toBeGreaterThan(100);
    expect(relevant.filter((f) => !run([f]).specs.includes(AXE_SPEC))).toEqual([]);
  });

  test("PP2: the other Axe paths bring it too; a Go-only change does not", () => {
    for (const f of [
      "web-app/build/build.ts",
      "web-app/bun.lock",
      "web-app/package.json",
      "web-app/patches/x.patch",
      "web-app/index.html",
      "web-app/bunfig.toml",
      "server/web/embed.go",
      "server/middleware/static.go",
      "server/middleware/auth.go",
      "Makefile",
    ]) {
      expect({ f, axe: run([f]).specs.includes(AXE_SPEC) }).toEqual({ f, axe: true });
    }
    expect(run(["go.mod"]).specs).not.toContain(AXE_SPEC);
  });

  test("PP3: mode all runs the changed spec, the safety net and the rotation, not the whole suite", () => {
    expect(run(["go.mod", "tests/e2e/alias.spec.ts"]).specs).toEqual(["alias.spec.ts", "big-a.spec.ts", "route-smoke.spec.ts", "smoke.spec.ts"]);
  });

  test("PP4: an unknown change list (listing failed) still selects, Axe included", () => {
    expect(run([]).specs).toEqual([AXE_SPEC, "big-a.spec.ts", "route-smoke.spec.ts", "smoke.spec.ts"]);
  });

  test("PP5: mode none selects nothing", () => {
    expect(run(["docs/x.md"]).specs).toEqual([]);
  });

  test("PP6: only rotation specs are trimmed to fit the budget", () => {
    const heavy = { specSeconds: { ...timings.specSeconds, "alias.spec.ts": MAX_ESTIMATED_S * WORKERS, "big-a.spec.ts": 500, "big-b.spec.ts": 5 } };
    const p = run(["tests/e2e/alias.spec.ts"], ["big-a.spec.ts", "big-b.spec.ts"], heavy);
    expect(p.specs).toContain("alias.spec.ts");
    expect(p.specs).not.toContain("big-a.spec.ts");
    expect(p.trimmed).toBe(2);
  });

  test("PP7: names Playwright does not know, such as a deleted spec, are dropped", () => {
    expect(run(["tests/e2e/gone.spec.ts"], ["also-gone.spec.ts"]).specs).toEqual(["route-smoke.spec.ts", "smoke.spec.ts"]);
  });
});
