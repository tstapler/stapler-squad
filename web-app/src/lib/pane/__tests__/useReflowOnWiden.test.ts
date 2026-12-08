import { act, renderHook } from "@testing-library/react";
import { useCallback, useReducer } from "react";
import { paneReducer } from "../paneReducer";
import { layoutFits } from "../paneAutoLayout";
import { useReflowOnWiden } from "../useReflowOnWiden";
import { getAllLeaves } from "../paneUtils";
import type { LeafPane, PaneNode, PaneState } from "../paneTypes";

const detail = (id: string): LeafPane => ({
  type: "leaf", id, viewKind: "session-detail", sessionId: `sess-${id}`, activeTab: "terminal",
});
const columns = (ids: string[]): PaneNode =>
  ids.length === 1
    ? detail(ids[0])
    : { type: "split", id: `s-${ids[0]}`, direction: "vertical", ratio: 1 / ids.length, first: detail(ids[0]), second: columns(ids.slice(1)) };
const stateWith = (ids: string[]): PaneState => ({ root: columns(ids), focusedPaneId: ids[0], zoomedPaneId: null });

const setWidth = (width: number) => Object.defineProperty(window, "innerWidth", { configurable: true, value: width });

function setup(initial: PaneState, width: number, isRestored = true) {
  setWidth(width);
  const view = renderHook(
    ({ isNarrow }) => {
      const [state, dispatch] = useReducer(paneReducer, initial);
      const reflow = useCallback(() => dispatch({ type: "AUTO_LAYOUT", viewportWidth: window.innerWidth }), []);
      useReflowOnWiden(isNarrow, isRestored, state.root, reflow);
      return state;
    },
    { initialProps: { isNarrow: width < 900 } },
  );
  const resize = (next: number) =>
    act(() => {
      setWidth(next);
      view.rerender({ isNarrow: next < 900 });
    });
  return { view, resize };
}

describe("useReflowOnWiden", () => {
  afterEach(() => setWidth(1024));

  it("leaves the saved arrangement untouched across a wide -> narrow -> wide round trip", () => {
    const initial = stateWith(["a", "b", "c"]);
    const { view, resize } = setup(initial, 1920);
    resize(700);
    expect(view.result.current).toBe(initial);
    resize(1920);
    expect(view.result.current).toBe(initial);
  });

  it("re-flows when widening to a width the layout does not fit, keeping every session", () => {
    const initial = stateWith(["a", "b", "c", "d", "e"]);
    const { view, resize } = setup(initial, 2600);
    resize(700);
    expect(view.result.current).toBe(initial);
    resize(1280);
    expect(view.result.current).not.toBe(initial);
    expect(layoutFits(view.result.current.root, 1280)).toBe(true);
    expect(getAllLeaves(view.result.current.root).map((l) => l.sessionId).sort()).toEqual(
      ["sess-a", "sess-b", "sess-c", "sess-d", "sess-e"],
    );
  });

  it("respects a saved layout on load, even while ViewportProvider still reports narrow", () => {
    const initial = stateWith(["a", "b", "c", "d", "e"]);
    setWidth(1280);
    const view = renderHook(
      ({ isNarrow }) => {
        const reflow = jest.fn();
        useReflowOnWiden(isNarrow, true, initial.root, reflow);
        return reflow;
      },
      { initialProps: { isNarrow: true } },
    );
    view.rerender({ isNarrow: false });
    expect(view.result.current).not.toHaveBeenCalled();
  });

  it("does nothing before the windows are restored", () => {
    const initial = stateWith(["a", "b", "c", "d", "e"]);
    const { view, resize } = setup(initial, 700, false);
    resize(1280);
    expect(view.result.current).toBe(initial);
  });
});
