import {
  argvElementError,
  argvError,
  envNamesError,
  parseEnvNames,
  previewArgv,
  splitCommandLine,
  targetError,
} from "./remoteCommandValidation";

describe("remoteCommandValidation", () => {
  it("splits a command line on any whitespace without quote handling", () => {
    expect(splitCommandLine("  <wrapper>  ssh\t--stdio {target} ")).toEqual(["<wrapper>", "ssh", "--stdio", "{target}"]);
    expect(splitCommandLine('a "b c"')).toEqual(["a", '"b', 'c"']);
  });

  it("flags whitespace, empty rows and unknown placeholders per element", () => {
    expect(argvElementError("a b")).toMatch(/contains a space/);
    expect(argvElementError("")).toMatch(/Enter an argument/);
    expect(argvElementError("{host}")).toMatch(/Unknown placeholder \{host\}/);
    expect(argvElementError("{target}")).toBeNull();
    expect(argvElementError("{name}")).toBeNull();
    expect(argvElementError("--stdio")).toBeNull();
  });

  it("has no `--` rule for the stdio kind", () => {
    expect(argvError(["<wrapper>", "ssh", "--stdio", "{target}"])).toBeNull();
    expect(argvError([])).toMatch(/Add the command/);
    expect(argvError(["ok", "a b"])).toMatch(/^Argument 2:/);
  });

  it("validates the workspace like the server's TargetName", () => {
    expect(targetError("my-workspace_1.a@b:c/d")).toBeNull();
    expect(targetError("")).not.toBeNull();
    expect(targetError("-leading")).not.toBeNull();
    expect(targetError("a/../b")).not.toBeNull();
    expect(targetError("a".repeat(129))).not.toBeNull();
  });

  it("parses env names and rejects assignments", () => {
    expect(parseEnvNames("A, B  C,,D")).toEqual(["A", "B", "C", "D"]);
    expect(envNamesError("A,B")).toBeNull();
    expect(envNamesError("")).toBeNull();
    expect(envNamesError("A=1")).toMatch(/not a valid variable name/);
  });

  it("expands placeholders for the preview and keeps them visible while empty", () => {
    expect(previewArgv(["w", "ssh", "--stdio", "{target}"], "box", "ws1")).toEqual(["w", "ssh", "--stdio", "ws1"]);
    expect(previewArgv(["{name}", "{target}"], "", "")).toEqual(["{name}", "{target}"]);
  });
});
