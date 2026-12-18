import { selectQueueDetailMode } from "../queueDetailMode";
import type { RowKind } from "../reviewRowFields";

describe("selectQueueDetailMode (R3 provisional table)", () => {
  it.each<[RowKind, string]>([["approval", "ask"], ["question", "ask"]])("narrow: %s opens ask-first", (kind, mode) => {
    expect(selectQueueDetailMode(kind, false)).toBe(mode);
  });

  it.each<RowKind>(["stuck", "error", "idle", "done", "commit", "other"])("narrow: %s is terminal-first until AskSnippet", (kind) => {
    expect(selectQueueDetailMode(kind, false)).toBe("terminal");
  });

  it.each<RowKind>(["approval", "question", "stuck", "idle"])("wide: %s splits ask and terminal", (kind) => {
    expect(selectQueueDetailMode(kind, true)).toBe("split");
  });

  it("an unknown kind never opens ask-first", () => {
    expect(selectQueueDetailMode(undefined, false)).toBe("terminal");
  });
});
