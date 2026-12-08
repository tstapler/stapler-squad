import { paneReducer } from "../paneReducer";
import { autoLayoutPaneState, layoutFits } from "../paneAutoLayout";
import { getAllLeaves } from "../paneUtils";
import type { LeafPane, PaneNode, PaneState } from "../paneTypes";

const detail = (id: string, sessionId: string | null): LeafPane => ({
  type: "leaf", id, viewKind: "session-detail", sessionId, activeTab: "terminal",
});
const list = (id: string): LeafPane => ({ type: "leaf", id, viewKind: "session-list", sessionId: null, activeTab: "terminal" });
const vsplit = (id: string, first: PaneNode, second: PaneNode): PaneNode => ({
  type: "split", id, direction: "vertical", ratio: 0.5, first, second,
});

// Sessions list + three detail panes, all side by side (a wide-monitor layout).
function wideState(): PaneState {
  const root = vsplit("s1", list("L"), vsplit("s2", detail("a", "sess-a"), vsplit("s3", detail("b", "sess-b"), detail("c", "sess-c"))));
  return { root, focusedPaneId: "b", zoomedPaneId: "c" };
}

const assignments = (s: PaneState) =>
  getAllLeaves(s.root).map((l) => `${l.id}:${l.viewKind}:${l.sessionId}`).sort();

describe("autoLayoutPaneState", () => {
  it.each([500, 800, 1100, 1500, 2600])("keeps every pane and its session at %ipx", (width) => {
    const before = wideState();
    const after = autoLayoutPaneState(before, width);
    expect(assignments(after)).toEqual(assignments(before));
  });

  it("stacks all panes on a narrow viewport", () => {
    const after = autoLayoutPaneState(wideState(), 700);
    const dirs: string[] = [];
    const walk = (n: PaneNode) => { if (n.type === "split") { dirs.push(n.direction); walk(n.first); walk(n.second); } };
    walk(after.root);
    expect(dirs.length).toBe(3);
    expect(new Set(dirs)).toEqual(new Set(["horizontal"]));
  });

  // "(a|b)" is side by side, "[a/b]" is stacked.
  const shape = (n: PaneNode): string => {
    if (n.type === "leaf") return n.id;
    const [open, sep, close] = n.direction === "vertical" ? ["(", "|", ")"] : ["[", "/", "]"];
    return `${open}${shape(n.first)}${sep}${shape(n.second)}${close}`;
  };

  it.each([
    [1100, "(L|[[a/b]/c])"],
    [1280, "(L|[(a|b)/c])"],
    [1366, "(L|[(a|b)/c])"],
    [1500, "(L|[(a|b)/c])"],
    [2600, "(L|((a|b)|c))"],
  ])("puts the session list left of the detail grid at %ipx", (width, expected) => {
    const after = autoLayoutPaneState(wideState(), width);
    expect(shape(after.root)).toBe(expected);
    expect(layoutFits(after.root, width)).toBe(true);
  });

  it("reports a layout that is too narrow for its panes", () => {
    const wide = autoLayoutPaneState(wideState(), 2600).root;
    expect(layoutFits(wide, 2600)).toBe(true);
    expect(layoutFits(wide, 900)).toBe(false);
  });

  it("keeps focus, clears zoom, and repoints focus if the leaf is gone", () => {
    expect(autoLayoutPaneState(wideState(), 1500)).toMatchObject({ focusedPaneId: "b", zoomedPaneId: null });
    const missing = { ...wideState(), focusedPaneId: "gone" };
    expect(getAllLeaves(autoLayoutPaneState(missing, 1500).root).map((l) => l.id)).toContain(
      autoLayoutPaneState(missing, 1500).focusedPaneId,
    );
  });

  it("returns a single-pane state untouched", () => {
    const s: PaneState = { root: detail("only", "x"), focusedPaneId: "only", zoomedPaneId: null };
    expect(autoLayoutPaneState(s, 500)).toBe(s);
  });

  it("is reachable through the reducer", () => {
    const after = paneReducer(wideState(), { type: "AUTO_LAYOUT", viewportWidth: 600 });
    expect(assignments(after)).toEqual(assignments(wideState()));
  });
});
