import React from "react";
import { render, screen, fireEvent, act, waitFor } from "@testing-library/react";
import { WindowOverview } from "../WindowOverview";
import { WindowTabStrip } from "../WindowTabStrip";
import type { NamedWindow } from "@/lib/window/windowTypes";
import type { PaneState } from "@/lib/pane/paneTypes";

const splitState: PaneState = {
  focusedPaneId: "a",
  zoomedPaneId: null,
  root: {
    type: "split",
    id: "s",
    direction: "vertical",
    ratio: 0.5,
    first: { type: "leaf", id: "a", viewKind: "session-detail", sessionId: "s1", activeTab: "terminal" },
    second: { type: "leaf", id: "b", viewKind: "session-detail", sessionId: null, activeTab: "terminal" },
  },
};

const windows: NamedWindow[] = [
  { id: "w1", name: "Alpha", paneState: splitState },
  { id: "w2", name: "Beta", paneState: splitState },
];
const getSessionTitle = (id: string) => (id === "s1" ? "Fix login bug" : undefined);

describe("WindowOverview", () => {
  it("shows each window's name and its panes' session titles", () => {
    render(
      <WindowOverview windows={windows} currentWindowId="w1" getSessionTitle={getSessionTitle}
        onSwitch={jest.fn()} onClose={jest.fn()} />,
    );
    expect(screen.getByText("1. Alpha")).toBeInTheDocument();
    expect(screen.getByText("2. Beta")).toBeInTheDocument();
    expect(screen.getAllByText("Fix login bug")).toHaveLength(2);
    expect(screen.getAllByText("Empty")).toHaveLength(2);
  });

  it("switches and closes on card click, digit key, and closes on Escape", () => {
    const onSwitch = jest.fn();
    const onClose = jest.fn();
    render(
      <WindowOverview windows={windows} currentWindowId="w1" getSessionTitle={getSessionTitle}
        onSwitch={onSwitch} onClose={onClose} />,
    );
    fireEvent.click(screen.getByTestId("window-preview-w2"));
    expect(onSwitch).toHaveBeenLastCalledWith("w2");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "1" });
    expect(onSwitch).toHaveBeenLastCalledWith("w1");
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(3);
  });
});

describe("WindowOverview modal behaviour", () => {
  const tick = () => new Promise<void>((resolve) => setTimeout(resolve, 0));

  function Host({ onClose }: { onClose: () => void }) {
    const [open, setOpen] = React.useState(false);
    return (
      <>
        {// analytics-exempt
        <button type="button" onClick={() => setOpen(true)}>open overview</button>}
        {open && (
          <WindowOverview windows={windows} currentWindowId="w1" getSessionTitle={getSessionTitle}
            onSwitch={jest.fn()} onClose={() => { onClose(); setOpen(false); }} />
        )}
      </>
    );
  }

  it("is a labelled modal dialog whose scroll body takes focus on open", () => {
    render(<WindowOverview windows={windows} currentWindowId="w1" getSessionTitle={getSessionTitle}
      onSwitch={jest.fn()} onClose={jest.fn()} />);
    const dialog = screen.getByRole("dialog", { name: "Workspace overview" });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(dialog).toHaveAttribute("data-testid", "window-overview");
    expect(document.activeElement).toBe(dialog.querySelector("[tabindex='-1']"));
  });

  it("calls onClose once for Escape, closes on a backdrop press, and returns focus to the opener", async () => {
    const onClose = jest.fn();
    render(<Host onClose={onClose} />);
    const opener = screen.getByText("open overview");
    opener.focus();
    fireEvent.click(opener);
    fireEvent.keyDown(document.activeElement as HTMLElement, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(document.activeElement).toBe(opener));

    fireEvent.click(opener);
    await act(tick);
    fireEvent.pointerDown(screen.getByTestId("window-overview-backdrop"));
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});

describe("WindowTabStrip hover preview", () => {
  // jsdom has no PointerEvent, so fireEvent would drop `pointerType`.
  beforeAll(() => {
    if (typeof window.PointerEvent === "undefined") {
      class PointerEventPolyfill extends MouseEvent {
        pointerType: string;
        constructor(type: string, init: MouseEventInit & { pointerType?: string } = {}) {
          super(type, init);
          this.pointerType = init.pointerType ?? "";
        }
      }
      (window as unknown as { PointerEvent: unknown }).PointerEvent = PointerEventPolyfill;
    }
  });
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it("opens a preview of every window after hovering the strip", () => {
    render(
      <WindowTabStrip windows={windows} currentWindowId="w1" onSwitch={jest.fn()} onCreate={jest.fn()}
        onClose={jest.fn()} onRename={jest.fn()} getWindows={() => windows} getSessionTitle={getSessionTitle} />,
    );
    expect(screen.queryByTestId("window-hover-preview")).toBeNull();
    const strip = screen.getByRole("tablist").parentElement as HTMLElement;

    fireEvent.pointerEnter(strip, { pointerType: "touch" });
    act(() => { jest.advanceTimersByTime(400); });
    expect(screen.queryByTestId("window-hover-preview")).toBeNull();

    fireEvent.pointerEnter(strip, { pointerType: "mouse" });
    act(() => { jest.advanceTimersByTime(400); });
    expect(screen.getByTestId("window-hover-preview")).toBeInTheDocument();
    expect(screen.getAllByText("Fix login bug")).toHaveLength(2);
  });

  it.each([
    { device: "no input that can hover", matching: ["(hover: none)", "(any-hover: none)"], opens: false },
    { device: "a touch tablet with a mouse attached", matching: ["(hover: none)"], opens: true },
  ])("on $device, a mouse pointer opens the preview: $opens", ({ matching, opens }) => {
    // Not jest.spyOn: jest.setup.js's matchMedia is already a mock, and mockRestore() would blank it.
    const original = window.matchMedia;
    window.matchMedia = (query) => ({ matches: matching.includes(query) }) as MediaQueryList;
    try {
      render(
        <WindowTabStrip windows={windows} currentWindowId="w1" onSwitch={jest.fn()} onCreate={jest.fn()}
          onClose={jest.fn()} onRename={jest.fn()} getWindows={() => windows} getSessionTitle={getSessionTitle} />,
      );

      fireEvent.pointerEnter(screen.getByRole("tablist").parentElement as HTMLElement, { pointerType: "mouse" });
      act(() => { jest.advanceTimersByTime(400); });

      expect(screen.queryByTestId("window-hover-preview") !== null).toBe(opens);
    } finally {
      window.matchMedia = original;
    }
  });
});
