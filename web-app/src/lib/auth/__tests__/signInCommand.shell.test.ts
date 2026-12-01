/**
 * @jest-environment node
 */
import { execFileSync, spawnSync } from "child_process";
import * as fs from "fs";
import * as os from "os";
import * as path from "path";
import { WORKSPACE_PLACEHOLDER, shQuote, signInCommand } from "../signInCommand";

const ORIGIN = "https://app.example.test";

function sh(shell: string, script: string, cwd?: string): string {
  return execFileSync(shell, ["-c", script], { encoding: "utf8", cwd });
}

function hasShell(shell: string): boolean {
  return spawnSync(shell, ["-c", "true"]).status === 0;
}

describe("shQuote", () => {
  const inputs = ["'", "$(id)", "`id`", "a\nb", ";", '"', "’", "＇", "x".repeat(10_000)];

  it.each(inputs.map((x) => [x.length > 20 ? `${x.length} chars` : JSON.stringify(x), x]))(
    "shQuote_should_RoundTripThroughSh_When_InputContainsMetacharacters %s",
    (_name, input) => {
      expect(sh("sh", `printf %s ${shQuote(input)}`)).toBe(input);
    },
  );
});

describe("signInCommand under a real shell", () => {
  it("signInCommand_should_ParseWithShDashN_When_BuilderProducesCommand", () => {
    const cmd = signInCommand(ORIGIN, "ws1", ".stapler-squad/workspaces/ab12cd/auth/local-api-token.header") as string;

    expect(() => execFileSync("sh", ["-n", "-c", cmd])).not.toThrow();
    expect(() => execFileSync("sh", ["-n", "-c", signInCommand(ORIGIN) as string])).not.toThrow();
  });

  it("signInCommand_should_SurviveOneMoreShQuote_When_NestedInShDashC", () => {
    const cmd = signInCommand(ORIGIN, "ws1") as string;

    expect(sh("sh", `printf %s ${shQuote(cmd)}`)).toBe(cmd);
  });

  it("signInCommand_should_PrintTheLink_When_RemotePartRunsAgainstAFakeCurl", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "signin-fake-curl-"));
    try {
      fs.writeFileSync(path.join(dir, "curl"), '#!/bin/sh\nprintf \'{"code":"abc123"}\'\n', { mode: 0o755 });
      const cmd = signInCommand(ORIGIN, "ws1") as string;
      const remote = cmd.slice("work ssh ws1 -- ".length);

      const out = execFileSync("sh", ["-c", `eval ${remote}`], { encoding: "utf8", env: { ...process.env, PATH: `${dir}:${process.env.PATH}` } });

      expect(out.trim()).toBe("https://app.example.test/auth/local-login?code=abc123");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it.each([
    ["an error body", '{"error":"nope"}'],
    ["an empty body", ""],
    ["a code with unsafe characters", '{"code":"a;b"}'],
  ])("signInCommand_should_FailWithoutALink_When_MintReturns %s", (_name, body) => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "signin-bad-mint-"));
    try {
      fs.writeFileSync(path.join(dir, "curl"), `#!/bin/sh\nprintf '%s' '${body}'\n`, { mode: 0o755 });
      const cmd = signInCommand(ORIGIN, "ws1") as string;
      const remote = cmd.slice("work ssh ws1 -- ".length);

      const result = spawnSync("sh", ["-c", `eval ${remote}`], { encoding: "utf8", env: { ...process.env, PATH: `${dir}:${process.env.PATH}` } });

      expect(result.status).not.toBe(0);
      expect(result.stdout).toBe("");
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  it("signInCommand_should_PassExactlyFourArgsAndRunNothingElse_When_LabelHintOrOriginIsHostile", () => {
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "signin-fake-work-"));
    const marker = path.join(dir, "PWNED");
    try {
      fs.writeFileSync(path.join(dir, "work"), '#!/bin/sh\nprintf "%s\\n" "$#" "$1" "$2" "$3" > "$FAKE_WORK_OUT"\n', { mode: 0o755 });
      const labels = ["a'b", "$(touch PWNED)", "`touch PWNED`", "a;touch PWNED", "a b", "-N", "--", "ws\u2019x"];
      const hints = ["a'b.header", "$(touch PWNED).header", "../x.header", "/etc/x.header", "a b.header", "x"];
      const cases: Array<[string, string]> = [
        ...labels.map((l): [string, string] => [l, ".stapler-squad/auth/local-api-token.header"]),
        ...hints.map((h): [string, string] => ["ws1", h]),
      ];
      for (const [label, hint] of cases) {
        const out = path.join(dir, "out.txt");
        const cmd = signInCommand(ORIGIN, label, hint) as string;
        execFileSync("sh", ["-c", cmd], { cwd: dir, env: { ...process.env, PATH: `${dir}:${process.env.PATH}`, FAKE_WORK_OUT: out } });
        const [argc, first, , third] = fs.readFileSync(out, "utf8").split("\n");
        expect([argc, first, third]).toEqual(["4", "ssh", "--"]);
        expect(fs.existsSync(marker)).toBe(false);
      }
      expect(signInCommand("https://a;b.example.test", "ws1")).toBeNull();
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });

  const shells = ["sh", "bash", "zsh"];
  it.each(shells)("signInCommand_should_FailSafelyWithNoSideEffects_When_PlaceholderUnreplacedIn %s", (shell) => {
    if (!hasShell(shell)) {
      console.warn(`skipped: ${shell} is not installed in this environment`);
      return;
    }
    const dir = fs.mkdtempSync(path.join(os.tmpdir(), "signin-placeholder-"));
    try {
      fs.writeFileSync(path.join(dir, WORKSPACE_PLACEHOLDER), "");
      const before = fs.readdirSync(dir).sort();
      const result = spawnSync(shell, ["-c", signInCommand(ORIGIN) as string], { cwd: dir, encoding: "utf8" });

      expect(result.status).not.toBe(0);
      expect(fs.readdirSync(dir).sort()).toEqual(before);
    } finally {
      fs.rmSync(dir, { recursive: true, force: true });
    }
  });
});
