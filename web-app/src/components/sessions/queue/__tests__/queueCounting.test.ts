import { Priority } from "@/gen/session/v1/types_pb";
import { attentionSummary, needsDecision, needsDecisionCount, orderNeedsFirst } from "../queueCounting";

const mk = (priority: Priority, id = "x") => ({ priority, id });

describe("queue counting rule", () => {
  test("counts every priority except LOW as needing a decision", () => {
    const items = [mk(Priority.URGENT), mk(Priority.HIGH), mk(Priority.MEDIUM), mk(Priority.LOW), mk(Priority.LOW)];
    expect(needsDecisionCount(items)).toBe(3);
    expect(needsDecision(mk(Priority.LOW))).toBe(false);
  });

  test("orderNeedsFirst puts decisions first and keeps each group's order", () => {
    const ordered = orderNeedsFirst([mk(Priority.LOW, "a"), mk(Priority.HIGH, "b"), mk(Priority.LOW, "c"), mk(Priority.MEDIUM, "d")]);
    expect(ordered.map((i) => i.id)).toEqual(["b", "d", "a", "c"]);
  });

  test("attentionSummary reads the same as the strip", () => {
    expect(attentionSummary([])).toBe("Nothing needs you");
    expect(attentionSummary([mk(Priority.HIGH)])).toBe("1 needs you");
    expect(attentionSummary([mk(Priority.LOW), mk(Priority.LOW)])).toBe("Nothing needs you, 2 informational");
    expect(attentionSummary([mk(Priority.HIGH), mk(Priority.URGENT), mk(Priority.LOW)])).toBe("2 need you, 1 informational");
  });
});
