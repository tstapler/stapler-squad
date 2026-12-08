import type { LeafPane, PaneNode, PaneState } from "./paneTypes";
import { generatePaneId, getAllLeaves } from "./paneUtils";

/** Viewports narrower than this collapse to one visible pane (matches ViewportProvider's isInnerScreen). */
export const NARROW_VIEWPORT_PX = 900;
// 600 gives common laptop widths (1280, 1366) two detail columns.
const TARGET_PANE_WIDTH_PX = 600;
const MIN_LIST_WIDTH_PX = 240;
const MIN_DETAIL_WIDTH_PX = 360;
const MAX_COLUMNS = 3;

/** Balanced binary chain over `nodes` along `direction`, giving each leaf equal space. */
function chain(nodes: PaneNode[], direction: "horizontal" | "vertical"): PaneNode {
  if (nodes.length === 1) return nodes[0];
  const mid = Math.ceil(nodes.length / 2);
  return {
    type: "split",
    id: generatePaneId(),
    direction,
    ratio: mid / nodes.length,
    first: chain(nodes.slice(0, mid), direction),
    second: chain(nodes.slice(mid), direction),
  };
}

function columnsFor(viewportWidth: number, detailCount: number): number {
  const fit = Math.floor(viewportWidth / TARGET_PANE_WIDTH_PX);
  return Math.max(1, Math.min(MAX_COLUMNS, fit, detailCount));
}

/** Whether every pane of `node` gets a usable width when the tree is `widthPx` wide. */
export function layoutFits(node: PaneNode, widthPx: number): boolean {
  if (node.type === "leaf") {
    return widthPx >= (node.viewKind === "session-list" ? MIN_LIST_WIDTH_PX : MIN_DETAIL_WIDTH_PX);
  }
  // "vertical" is a vertical divider: the children sit side by side and share the width.
  const sideBySide = node.direction === "vertical";
  return (
    layoutFits(node.first, sideBySide ? widthPx * node.ratio : widthPx) &&
    layoutFits(node.second, sideBySide ? widthPx * (1 - node.ratio) : widthPx)
  );
}

/**
 * Re-arranges the existing leaves for `viewportWidth` without adding, removing or
 * re-assigning any of them, so a workspace's session assignment survives. Narrow
 * viewports get a plain stack (the renderer shows one pane at a time there); wide ones
 * get the session list on the left and detail panes in a grid of up to three columns.
 */
export function autoLayoutPaneState(state: PaneState, viewportWidth: number): PaneState {
  const leaves = getAllLeaves(state.root);
  if (leaves.length <= 1) return state;

  const lists = leaves.filter((l) => l.viewKind === "session-list");
  const details = leaves.filter((l) => l.viewKind !== "session-list");

  let root: PaneNode;
  if (viewportWidth < NARROW_VIEWPORT_PX || details.length === 0) {
    root = chain([...lists, ...details], "horizontal");
  } else {
    const cols = columnsFor(viewportWidth, details.length);
    const rows: PaneNode[] = [];
    for (let i = 0; i < details.length; i += cols) {
      rows.push(chain(details.slice(i, i + cols) as LeafPane[], "vertical"));
    }
    const grid = chain(rows, "horizontal");
    root =
      lists.length === 0
        ? grid
        : {
            type: "split",
            id: generatePaneId(),
            direction: "vertical",
            ratio: viewportWidth >= 1400 ? 0.2 : 0.28,
            first: chain(lists, "horizontal"),
            second: grid,
          };
  }

  const focusedPaneId = leaves.some((l) => l.id === state.focusedPaneId) ? state.focusedPaneId : leaves[0].id;
  return { root, focusedPaneId, zoomedPaneId: null };
}
