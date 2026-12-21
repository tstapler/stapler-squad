import { act, render, screen } from "@testing-library/react";
import type { Terminal as GhosttyWebTerminal } from "ghostty-web";
import { useGhosttyMagnifier, type GhosttyMagnifierControls } from "../GhosttySelectionMagnifier";

jest.mock("../XtermTerminal.css", () => ({ selectionMagnifier: "mag", selectionMagnifierCursor: "cur" }));

function fakeTerm(text: string) {
  const el = document.createElement("div");
  const canvas = document.createElement("canvas");
  canvas.getBoundingClientRect = () => ({ left: 0, top: 0, right: 400, bottom: 60, width: 400, height: 60, x: 0, y: 0, toJSON: () => ({}) });
  el.appendChild(canvas);
  return {
    element: el,
    cols: 40,
    rows: 3,
    renderer: { charWidth: 10, charHeight: 20 },
    getScrollbackLength: () => 0,
    getViewportY: () => 0,
    buffer: { active: { getLine: (y: number) => (y === 0 ? { length: 40, isWrapped: false, getCell: (x: number) => ({ getChars: () => text[x] ?? "", getWidth: () => 1 }) } : undefined) } },
  } as unknown as GhosttyWebTerminal;
}

let controls: GhosttyMagnifierControls;
function Harness({ term }: { term: GhosttyWebTerminal }) {
  controls = useGhosttyMagnifier(() => term);
  return <>{controls.bubble}</>;
}

describe("useGhosttyMagnifier", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    jest.spyOn(window, "requestAnimationFrame").mockImplementation((cb) => setTimeout(() => cb(0), 0) as unknown as number);
    jest.spyOn(window, "cancelAnimationFrame").mockImplementation((id) => clearTimeout(id));
  });
  afterEach(() => {
    jest.restoreAllMocks();
    jest.useRealTimers();
  });

  it("shows the row text with the underlined cursor char, then hides on end", () => {
    render(<Harness term={fakeTerm("hello world")} />);
    expect(screen.queryByTestId("ghostty-selection-magnifier")).toBeNull();
    act(() => {
      controls.onSelectionMove(65, 5); // col 6 -> "w"
      jest.runOnlyPendingTimers();
    });
    const bubble = screen.getByTestId("ghostty-selection-magnifier");
    expect(bubble.textContent?.startsWith("hello world")).toBe(true);
    expect(bubble.querySelector("span")?.textContent).toBe("w");
    act(() => controls.onSelectionEnd());
    expect(screen.queryByTestId("ghostty-selection-magnifier")).toBeNull();
  });

  it("a frame still pending when the selection ends does not resurrect the bubble", () => {
    render(<Harness term={fakeTerm("hello")} />);
    act(() => {
      controls.onSelectionMove(5, 5);
      controls.onSelectionEnd();
      jest.runOnlyPendingTimers();
    });
    expect(screen.queryByTestId("ghostty-selection-magnifier")).toBeNull();
  });
});
