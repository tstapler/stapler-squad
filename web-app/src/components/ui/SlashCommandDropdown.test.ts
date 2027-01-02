import { readFileSync } from "fs";
import path from "path";
import ts from "typescript";

type Rule = Record<string, unknown>;

// Jest maps every .css.ts to a stub and has no layout, so evaluate the source
// with a pass-through style() to pin the rules that fit a row on a phone.
function loadRules(): Record<string, Rule> {
  const source = readFileSync(path.join(__dirname, "SlashCommandDropdown.css.ts"), "utf8");
  const js = ts.transpileModule(source, { compilerOptions: { module: ts.ModuleKind.CommonJS } }).outputText;
  const token: unknown = new Proxy({}, { get: (_, key) => (key === Symbol.toPrimitive ? () => "0" : token) });
  const stubs = { style: (rule: Rule) => rule, vars: token };
  const exports: Record<string, Rule> = {};
  new Function("require", "exports", js)(() => stubs, exports);
  return exports;
}

it.each(["name", "title", "description"])("lets a long %s shrink and truncate", (part) => {
  const rule = loadRules()[part];

  expect(rule.flexShrink).not.toBe(0);
  expect(rule.minWidth).toBeDefined();
  expect(rule).toMatchObject({ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" });
});
