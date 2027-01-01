import { renderHook } from "@testing-library/react";
import { useSlashCommandSuggestions } from "../useSlashCommandSuggestions";
import type { SlashCommandInfo } from "../useSlashCommands";

const commands = [
  { name: "pkg:review", source: "plugin" },
  { name: "pkg:sub:lint", source: "plugin" },
  { name: "code:review", source: "user" },
  { name: "review", source: "builtin" },
] as SlashCommandInfo[];

const suggest = (input: string) =>
  renderHook(() => useSlashCommandSuggestions(input, input.length, commands)).result.current.suggestions.map(
    (c) => c.name,
  );

it("finds a plugin entry by its bare name, after full-name matches", () => {
  expect(suggest("/rev")).toEqual(["review", "pkg:review"]);
  expect(suggest("/sub:l")).toEqual(["pkg:sub:lint"]);
});

it("still matches by full name", () => {
  expect(suggest("/pkg:r")).toEqual(["pkg:review"]);
});
