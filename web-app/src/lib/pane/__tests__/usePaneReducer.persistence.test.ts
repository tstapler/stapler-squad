/**
 * Regression tests for usePaneReducer localStorage persistence.
 *
 * Bug: session assignments were wiped on every page reload because the restore
 * effect fired immediately with sessions=[] (Redux initial state) and
 * validateAndRepair cleared all saved session IDs against an empty validIds set.
 */
import { renderHook, act } from "@testing-library/react";
import { usePaneReducer } from "../usePaneReducer";
import { savePaneLayout } from "../usePaneLayout";
import type { PaneState, SplitPane, LeafPane } from "../paneTypes";

const LS_KEY = "cockpit.paneLayout";

beforeEach(() => {
  localStorage.clear();
});

function makeSavedLayout(sessionId: string): PaneState {
  const listLeaf: LeafPane = {
    type: "leaf",
    id: "list-pane",
    viewKind: "session-list",
    sessionId: null,
    activeTab: "terminal",
  };
  const detailLeaf: LeafPane = {
    type: "leaf",
    id: "detail-pane",
    viewKind: "session-detail",
    sessionId,
    activeTab: "terminal",
  };
  const split: SplitPane = {
    type: "split",
    id: "split-root",
    direction: "vertical",
    ratio: 0.4,
    first: listLeaf,
    second: detailLeaf,
  };
  return { root: split, focusedPaneId: "detail-pane", zoomedPaneId: null };
}

describe("usePaneReducer persistence", () => {
  it("usePaneReducer_should_preserveSessionIds_When_sessionsNotYetLoaded", () => {
    // Save a layout with a session assignment to localStorage.
    const saved = makeSavedLayout("session-abc");
    savePaneLayout(saved);

    // Render the hook with an empty sessions array (server hasn't responded yet).
    const { result } = renderHook(() => usePaneReducer([]));

    const [state] = result.current;
    const root = state.root as SplitPane;
    const detailPane = root.second as LeafPane;

    // Session ID must be preserved — not cleared to null.
    expect(detailPane.sessionId).toBe("session-abc");
  });

  it("usePaneReducer_should_preserveSessionIds_When_sessionStillExists", async () => {
    const saved = makeSavedLayout("session-abc");
    savePaneLayout(saved);

    const { result, rerender } = renderHook(
      ({ sessions }: { sessions: { id: string }[] }) => usePaneReducer(sessions),
      { initialProps: { sessions: [] as { id: string }[] } }
    );

    // Load sessions — session-abc is still alive.
    await act(async () => {
      rerender({ sessions: [{ id: "session-abc" }] });
    });

    const [state] = result.current;
    const root = state.root as SplitPane;
    const detailPane = root.second as LeafPane;

    // Valid session ID must survive the re-validate pass.
    expect(detailPane.sessionId).toBe("session-abc");
  });

  it("usePaneReducer_should_clearSessionId_When_sessionDeletedAfterLoad", async () => {
    const saved = makeSavedLayout("session-abc");
    savePaneLayout(saved);

    const { result, rerender } = renderHook(
      ({ sessions }: { sessions: { id: string }[] }) => usePaneReducer(sessions),
      { initialProps: { sessions: [] as { id: string }[] } }
    );

    // First: session is alive → IDs preserved.
    await act(async () => {
      rerender({ sessions: [{ id: "session-abc" }] });
    });

    // Then: session is deleted → re-validate must clear the stale ID.
    await act(async () => {
      rerender({ sessions: [] });
    });

    const [state] = result.current;
    const root = state.root as SplitPane;
    const detailPane = root.second as LeafPane;

    expect(detailPane.sessionId).toBeNull();
  });

  it("usePaneReducer_should_redirectFocusToList_When_focusedSessionDeleted", async () => {
    // The saved layout focuses the detail pane.
    savePaneLayout(makeSavedLayout("session-abc"));

    const { result, rerender } = renderHook(
      ({ sessions }: { sessions: { id: string }[] }) => usePaneReducer(sessions),
      { initialProps: { sessions: [] as { id: string }[] } }
    );
    await act(async () => {
      rerender({ sessions: [{ id: "session-abc" }] });
    });
    expect(result.current[0].focusedPaneId).toBe("detail-pane");

    // Only session deleted.
    await act(async () => {
      rerender({ sessions: [] });
    });

    expect(result.current[0].focusedPaneId).toBe("list-pane");
  });

  it("usePaneReducer_should_keepBothPanesAndRatio_When_focusedSessionDeleted", async () => {
    // Desktop shows every pane at once: deleting the focused session must only
    // clear its sessionId and move focus, never remove a pane or change the split.
    savePaneLayout(makeSavedLayout("session-abc"));
    const { result, rerender } = renderHook(
      ({ sessions }: { sessions: { id: string }[] }) => usePaneReducer(sessions),
      { initialProps: { sessions: [] as { id: string }[] } }
    );
    await act(async () => {
      rerender({ sessions: [{ id: "session-abc" }] });
    });
    await act(async () => {
      rerender({ sessions: [] });
    });

    const root = result.current[0].root as SplitPane;
    expect(root.type).toBe("split");
    expect(root.direction).toBe("vertical");
    expect(root.ratio).toBe(0.4);
    expect((root.first as LeafPane).id).toBe("list-pane");
    expect((root.second as LeafPane).id).toBe("detail-pane");
    expect((root.second as LeafPane).sessionId).toBeNull();
    expect(result.current[0].zoomedPaneId).toBeNull();
  });

  it("usePaneReducer_should_keepFocus_When_nonFocusedSessionDeleted", async () => {
    const base = makeSavedLayout("session-a");
    const split = base.root as SplitPane;
    const otherLeaf: LeafPane = {
      type: "leaf",
      id: "other-pane",
      viewKind: "session-detail",
      sessionId: "session-b",
      activeTab: "terminal",
    };
    savePaneLayout({
      ...base,
      root: { ...split, second: { ...split, id: "inner", first: split.second, second: otherLeaf } as SplitPane },
    });

    const { result, rerender } = renderHook(
      ({ sessions }: { sessions: { id: string }[] }) => usePaneReducer(sessions),
      { initialProps: { sessions: [] as { id: string }[] } }
    );
    await act(async () => {
      rerender({ sessions: [{ id: "session-a" }, { id: "session-b" }] });
    });

    // session-b (unfocused) deleted; focus stays on detail-pane (session-a).
    await act(async () => {
      rerender({ sessions: [{ id: "session-a" }] });
    });

    const [state] = result.current;
    expect(state.focusedPaneId).toBe("detail-pane");
    const ids = (function leaves(n: PaneState["root"]): LeafPane[] {
      return n.type === "leaf" ? [n] : [...leaves(n.first), ...leaves(n.second)];
    })(state.root);
    expect(ids.find((l) => l.id === "other-pane")?.sessionId).toBeNull();
  });

  it("usePaneReducer_should_restoreSplitRatio_When_layoutSaved", () => {
    const saved = makeSavedLayout("session-abc");
    savePaneLayout(saved);

    const { result } = renderHook(() => usePaneReducer([]));

    const [state] = result.current;
    const root = state.root as SplitPane;

    // Ratio of 0.4 must be restored from localStorage.
    expect(root.ratio).toBe(0.4);
  });
});
