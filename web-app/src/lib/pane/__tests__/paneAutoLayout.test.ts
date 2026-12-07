import { paneReducer } from "../paneReducer";
import { autoLayoutPaneState } from "../paneAutoLayout";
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

  it("uses a session-list column plus a two-column detail grid at 1500px", () => {
    const after = autoLayoutPaneState(wideState(), 1500);
    expect(after.root.type === "split" && after.root.direction).toBe("vertical");
    const grid = after.root.type === "split" ? after.root.second : null;
    // 3 detail panes in 2 columns -> two rows
    expect(grid?.type === "split" && grid.direction).toBe("horizontal");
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
