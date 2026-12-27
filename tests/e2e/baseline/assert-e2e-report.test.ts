import { spawnSync } from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";

const script = path.join(__dirname, "../scripts/assert-e2e-report.mjs");

function run(stats: Record<string, number>, ...flags: string[]) {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "e2e-report-"));
  const file = path.join(dir, "report.json");
  fs.writeFileSync(file, JSON.stringify({ stats, errors: [] }));
  const result = spawnSync("node", [script, file, ...flags], { encoding: "utf8" });
  fs.rmSync(dir, { recursive: true, force: true });
  return result.status;
}

describe("assert-e2e-report", () => {
  it("tolerates failed tests by default, because e2e-full.yml's comparator judges them", () => {
    expect(run({ expected: 5, unexpected: 2 })).toBe(0);
  });

  it("fails on a failed test with --fail-on-unexpected", () => {
    expect(run({ expected: 5, unexpected: 1 }, "--fail-on-unexpected")).toBe(1);
  });

  it("passes flaky tests with --fail-on-unexpected", () => {
    expect(run({ expected: 5, flaky: 2 }, "--fail-on-unexpected")).toBe(0);
  });

  it("fails when nothing ran", () => {
    expect(run({ skipped: 3 }, "--fail-on-unexpected")).toBe(1);
  });
});
