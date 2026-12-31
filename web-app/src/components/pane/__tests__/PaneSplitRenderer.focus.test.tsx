/**
 * Enforcement test for Bug 2 — focus outline shown on single pane.
 *
 * `leafContainer({ focused: isFocused })` applied the primary-color focus
 * outline even when there was only one pane (no competing pane to distinguish).
 * Fix: gate on `hasSplits` — only show the outline when multiple panes exist.
 *
 * Pre-fix failure: `leafContainer` called with `{ focused: true }` for single
 * pane. Post-fix: must be called with `{ focused: false }` regardless of
 * `isFocused` when there is only one leaf.
 */
import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { createPortal } from "react-dom";
import { PaneSplitRenderer } from "../PaneSplitRenderer";
import type { PaneState } from "@/lib/pane/paneTypes";
import type { Session } from "@/gen/session/v1/types_pb";

// Override the default CSS proxy mock with a spyable jest.fn() for leafContainer.
const mockLeafContainer = jest.fn((_args?: { focused?: boolean }) => "leafContainer");

jest.mock("@/styles/pane/paneSplit.css", () => ({
  splitContainer: jest.fn(() => "splitContainer"),
  leafContainer: (args?: { focused?: boolean }) => mockLeafContainer(args),
  leafZoomed: "leafZoomed",
  emptyPaneSlot: "emptyPaneSlot",
  paneBody: "paneBody",
}));

jest.mock("@/components/providers/ViewportProvider", () => ({
  useViewport: () => ({ isMobile: false, isFoldable: false, isInnerScreen: true }),
}));
jest.mock("@/components/sessions/SessionDetail", () => ({
  SessionDetail: () => <div data-testid="session-detail" />,
}));
// Every pane state in this file uses viewKind "session-detail", so
// SessionListPaneBody (which renders SessionList) never actually mounts --
// but PaneSplitRenderer.tsx still statically imports SessionList at module
// scope regardless of which branch runs at render time, transitively
// loading SessionCard -> RemoteConnectionIndicator -> its .css.ts module.
// That collides with this file's own jest.mock("@/styles/pane/paneSplit.css",
// ...) override above: Jest's moduleNameMapper maps every .css/.css.ts
// import to the SAME shared mock file (src/__mocks__/styleMock.js), so a
// jest.mock() targeting one .css specifier ends up registered against that
// shared resolved path and silently overrides EVERY other .css import in
// this test file too -- including RemoteConnectionIndicator.css, whose real
// `dots` export the mock factory above never defines, crashing this file's
// entire module load with "Cannot read properties of undefined (reading
// 'connected')" before a single test could run. Mocking SessionList (never
// actually exercised by this file's scenarios anyway) stops that import
// chain from loading at all, mirroring the SessionDetail/PaneHeader stubs
// already here.
jest.mock("@/components/sessions/SessionList", () => ({
  SessionList: () => <div data-testid="session-list" />,
}));
// Same collision as SessionList above, via a different import path: PaneSplitRenderer.tsx
// also statically imports SessionBoard (board-kanban-view), which transitively loads
// BoardCard -> SessionCard -> RemoteConnectionIndicator -> its .css.ts module.
jest.mock("@/components/sessions/SessionBoard", () => ({
  SessionBoard: () => <div data-testid="session-board" />,
}));
jest.mock("@/components/pane/PaneHeader", () => ({
  PaneHeader: () => <div data-testid="pane-header" />,
}));
jest.mock("@/components/pane/ResizeHandle", () => ({
  ResizeHandle: () => <div />,
}));

jest.mock("@/lib/contexts/CockpitActionsContext", () => ({
  useCockpitActions: () => ({}),
}));

jest.mock("@/components/pane/PaneContext", () => ({
  usePaneContext: () => ({
    pickerPendingSession: null,
    triggerPicker: jest.fn(),
    cancelPicker: jest.fn(),
    backlogIndex: new Map(),
  }),
}));

const singlePaneState: PaneState = {
  root: { type: "leaf", id: "p1", viewKind: "session-detail", sessionId: null, activeTab: "info" },
  focusedPaneId: "p1",
  zoomedPaneId: null,
};

const splitPaneState: PaneState = {
  root: {
    type: "split",
    id: "s1",
    direction: "vertical",
    ratio: 0.5,
    first: { type: "leaf", id: "p1", viewKind: "session-detail", sessionId: null, activeTab: "info" },
    second: { type: "leaf", id: "p2", viewKind: "session-detail", sessionId: null, activeTab: "info" },
  },
  focusedPaneId: "p1",
  zoomedPaneId: null,
};

// The pooled terminal is a portal rendered by TerminalPool, i.e. outside the leaf's React ancestry,
// but its DOM node is docked inside the leaf. A leaf onClick never sees clicks from it.
function PortalIntoLeaf({ leafTestId }: { leafTestId: string }) {
  const [host, setHost] = React.useState<HTMLElement | null>(null);
  React.useEffect(() => {
    const leaf = document.querySelector(`[data-testid="${leafTestId}"]`);
    const el = document.createElement("div");
    leaf?.appendChild(el);
    setHost(el);
    return () => el.remove();
  }, [leafTestId]);
  return host ? createPortal(<button data-testid="portal-terminal">term</button>, host) : null;
}

describe("PaneSplitRenderer — focusing a pane by pressing inside its portaled terminal", () => {
  it("dispatches FOCUS_PANE for the leaf that docks the portal", () => {
    const dispatch = jest.fn();
    render(
      <>
        <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
        <PortalIntoLeaf leafTestId="pane-leaf-p2" />
      </>
    );
    act(() => { fireEvent.pointerDown(screen.getByTestId("portal-terminal")); });
    expect(dispatch).toHaveBeenCalledWith({ type: "FOCUS_PANE", paneId: "p2" });
  });

  it("focuses the leaf on a keyboard click, but leaves a pointer click to pointerdown", () => {
    const dispatch = jest.fn();
    render(
      <>
        <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
        <PortalIntoLeaf leafTestId="pane-leaf-p2" />
      </>
    );
    act(() => { fireEvent.click(screen.getByTestId("portal-terminal"), { detail: 1 }); });
    expect(dispatch).not.toHaveBeenCalled();
    act(() => { fireEvent.click(screen.getByTestId("portal-terminal"), { detail: 0 }); });
    expect(dispatch).toHaveBeenCalledWith({ type: "FOCUS_PANE", paneId: "p2" });
  });

  it("does not re-dispatch when the pressed pane is already focused", () => {
    const dispatch = jest.fn();
    render(
      <>
        <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
        <PortalIntoLeaf leafTestId="pane-leaf-p1" />
      </>
    );
    act(() => { fireEvent.pointerDown(screen.getByTestId("portal-terminal")); });
    expect(dispatch).not.toHaveBeenCalled();
  });
});

describe("PaneSplitRenderer — pointerdown listener lifecycle and side effects", () => {
  const focusCalls = (d: jest.Mock) => d.mock.calls.filter(([a]) => a.type === "FOCUS_PANE");

  it("attaches one listener per leaf: a single press dispatches exactly once", () => {
    const dispatch = jest.fn();
    render(
      <>
        <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
        <PortalIntoLeaf leafTestId="pane-leaf-p2" />
      </>
    );
    act(() => { fireEvent.pointerDown(screen.getByTestId("portal-terminal")); });
    expect(focusCalls(dispatch)).toHaveLength(1);
  });

  it("uses the latest dispatch and focused state after a re-render, never a stale one", () => {
    const first = jest.fn();
    const second = jest.fn();
    const ui = (dispatch: jest.Mock, state: PaneState) => (
      <>
        <PaneSplitRenderer state={state} dispatch={dispatch} sessions={[]} />
        <PortalIntoLeaf leafTestId="pane-leaf-p2" />
      </>
    );
    const { rerender } = render(ui(first, splitPaneState));
    rerender(ui(second, splitPaneState));
    act(() => { fireEvent.pointerDown(screen.getByTestId("portal-terminal")); });
    expect(focusCalls(first)).toHaveLength(0);
    expect(focusCalls(second)).toEqual([[{ type: "FOCUS_PANE", paneId: "p2" }]]);

    // Once p2 is the focused pane, pressing it again is a no-op (reads the current focus, not the old one).
    second.mockClear();
    rerender(ui(second, { ...splitPaneState, focusedPaneId: "p2" }));
    act(() => { fireEvent.pointerDown(screen.getByTestId("portal-terminal")); });
    expect(focusCalls(second)).toHaveLength(0);
  });

  it("removes the listener on unmount", () => {
    const dispatch = jest.fn();
    const { unmount } = render(
      <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
    );
    const leaf = screen.getByTestId("pane-leaf-p2");
    unmount();
    act(() => { fireEvent.pointerDown(leaf); });
    expect(dispatch).not.toHaveBeenCalled();
  });

  it("neither prevents default nor stops propagation, and the control still gets its click", () => {
    const dispatch = jest.fn();
    const onControlClick = jest.fn();
    const seenAtDocument = jest.fn();
    document.addEventListener("pointerdown", seenAtDocument);
    function ControlInLeaf() {
      const [host, setHost] = React.useState<HTMLElement | null>(null);
      React.useEffect(() => {
        const el = document.createElement("div");
        document.querySelector('[data-testid="pane-leaf-p2"]')?.appendChild(el);
        setHost(el);
        return () => el.remove();
      }, []);
      return host
        ? createPortal(
            // analytics-exempt
            <button data-testid="leaf-control" onClick={onControlClick}>menu</button>,
            host,
          )
        : null;
    }
    render(
      <>
        <PaneSplitRenderer state={splitPaneState} dispatch={dispatch} sessions={[]} />
        <ControlInLeaf />
      </>
    );
    const control = screen.getByTestId("leaf-control");
    let notPrevented = true;
    act(() => { notPrevented = fireEvent.pointerDown(control); });
    fireEvent.click(control, { detail: 1 }); // a real pointer click; detail 0 means keyboard
    document.removeEventListener("pointerdown", seenAtDocument);

    expect(notPrevented).toBe(true);
    expect(seenAtDocument).toHaveBeenCalledTimes(1);
    expect(onControlClick).toHaveBeenCalledTimes(1);
    expect(focusCalls(dispatch)).toEqual([[{ type: "FOCUS_PANE", paneId: "p2" }]]);
  });
});

describe("PaneSplitRenderer — focus outline gate (Bug 2)", () => {
  beforeEach(() => {
    mockLeafContainer.mockClear();
  });

  it("calls leafContainer with focused:false for a single pane, even if that pane is focused", () => {
    // Single pane: p1 is focused (focusedPaneId === p1.id) but hasSplits is false
    render(
      <PaneSplitRenderer state={singlePaneState} dispatch={jest.fn()} sessions={[]} />
    );

    expect(mockLeafContainer).toHaveBeenCalled();
    // Every leafContainer call must have focused: false — no outline on single pane
    for (const call of mockLeafContainer.mock.calls) {
      expect(call[0]).toEqual({ focused: false });
    }
  });

  it("calls leafContainer with focused:true for the focused pane when splits exist", () => {
    // Two panes: p1 is focused, hasSplits is true
    render(
      <PaneSplitRenderer state={splitPaneState} dispatch={jest.fn()} sessions={[]} />
    );

    const calls = mockLeafContainer.mock.calls.map((c) => c[0]);
    // The focused pane (p1) should receive focused:true
    expect(calls).toContainEqual({ focused: true });
    // The unfocused pane (p2) should receive focused:false
    expect(calls).toContainEqual({ focused: false });
  });

  it("calls leafContainer with focused:false for the unfocused pane when splits exist", () => {
    render(
      <PaneSplitRenderer state={splitPaneState} dispatch={jest.fn()} sessions={[]} />
    );

    const calls = mockLeafContainer.mock.calls.map((c) => c[0]);
    // p2 is not focused
    const unfocusedCalls = calls.filter((c) => c?.focused === false);
    expect(unfocusedCalls.length).toBeGreaterThanOrEqual(1);
  });
});
