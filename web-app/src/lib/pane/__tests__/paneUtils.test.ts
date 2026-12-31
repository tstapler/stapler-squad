
import { createLeaf, findLeaf, getMountedLeaves, initialPaneState, planLeafMove } from "../paneUtils";
import type { PaneNode, SplitPane } from "../paneTypes";

describe("planLeafMove", () => {
  const ids = ["a", "b", "c", "d"];

  it("moves forward as adjacent swaps and shifts the leaves in between back", () => {
    const plan = planLeafMove(ids, 0, 2, 1);
    expect(plan.swaps).toEqual([["a", "b"], ["b", "c"]]);
    expect(plan.focusIndex).toBe(0);
  });

  it("moves backward and shifts the leaves in between forward", () => {
    const plan = planLeafMove(ids, 3, 1, 2);
    expect(plan.swaps).toEqual([["d", "c"], ["c", "b"]]);
    expect(plan.focusIndex).toBe(3);
  });

  it("keeps focus on the moved content", () => {
    expect(planLeafMove(ids, 1, 3, 1).focusIndex).toBe(3);
  });

  it("leaves focus alone outside the moved range", () => {
    expect(planLeafMove(ids, 0, 1, 3).focusIndex).toBe(3);
  });

  it("does nothing for a no-op or out-of-range move", () => {
    expect(planLeafMove(ids, 2, 2, 0).swaps).toEqual([]);
    expect(planLeafMove(ids, 0, 9, 0).swaps).toEqual([]);
  });
});

import { titleFirstLine } from "../paneUtils";

describe("titleFirstLine", () => {
  it("returns the first non-empty line, trimmed", () => {
    expect(titleFirstLine("\n  Fix the bug  \nlong body")).toBe("Fix the bug");
  });
  it("returns a single-line title unchanged", () => {
    expect(titleFirstLine("Plain")).toBe("Plain");
  });
  it("falls back to the original when every line is blank", () => {
    expect(titleFirstLine("  \n ")).toBe("  \n ");
  });
});

describe("getMountedLeaves", () => {
  const leaf = (id: string) => createLeaf(id);
  const split = (id: string, first: PaneNode, second: PaneNode): SplitPane => ({
    type: "split", id, direction: "vertical", ratio: 0.5, first, second,
  });
  const root = split("s1", split("s2", leaf("a"), leaf("b")), split("s3", leaf("c"), leaf("d")));
  const ids = (focused: string, narrow: boolean) => getMountedLeaves(root, focused, narrow).map((l) => l.id);

  it("returns every leaf on a wide viewport", () => {
    expect(ids("b", false)).toEqual(["a", "b", "c", "d"]);
  });

  it("returns only the focused leaf on a narrow viewport", () => {
    for (const id of ["a", "b", "c", "d"]) expect(ids(id, true)).toEqual([id]);
  });

  it("follows the renderer to the last leaf when the focused id is not in the tree", () => {
    expect(ids("gone", true)).toEqual(["d"]);
  });
});

describe("initialPaneState focus", () => {
  const desktopWidth = window.innerWidth;
  afterEach(() => {
    window.innerWidth = desktopWidth;
  });

  const focusedViewKind = () => {
    const state = initialPaneState();
    return findLeaf(state.root, state.focusedPaneId)?.viewKind;
  };

  it("starts on the session list when only one pane fits", () => {
    window.innerWidth = 390;
    expect(focusedViewKind()).toBe("session-list");
  });

  it("starts on the detail pane when both panes fit", () => {
    window.innerWidth = 1280;
    expect(focusedViewKind()).toBe("session-detail");
  });
});
