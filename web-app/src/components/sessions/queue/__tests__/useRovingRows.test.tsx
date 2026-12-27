import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueueLiveRegion } from "../QueueLiveRegion";
import { useRovingRows } from "../useRovingRows";

function Harness({ ids, enabled = true, hidden = [], acted, total }: { ids: string[]; enabled?: boolean; hidden?: string[]; acted?: (id: string) => boolean; total?: number }) {
  const roving = useRovingRows(ids, { enabled, debounceMs: 400, actedOnHere: acted, total });
  return (
    <div>
      <input data-testid="outside-input" />
      <div role="list">
        {ids.filter((id) => !hidden.includes(id)).map((id) => (
          <div role="listitem" key={id}>
            <button data-testid={`row-${id}`} {...roving.getRowProps(id)}><span data-testid={`child-${id}`}>{id}</span></button>
          </div>
        ))}
      </div>
      <QueueLiveRegion message={roving.announcement} />
    </div>
  );
}

const row = (id: string) => screen.getByTestId(`row-${id}`);

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

describe("useRovingRows", () => {
  it("exposes exactly one tab stop", () => {
    render(<Harness ids={["a", "b", "c"]} />);
    const stops = ["a", "b", "c"].filter((id) => row(id).tabIndex === 0);
    expect(stops).toEqual(["a"]);
  });

  it("moves with arrows and j/k, clamped at both ends", () => {
    render(<Harness ids={["a", "b", "c"]} />);
    act(() => row("a").focus());
    fireEvent.keyDown(row("a"), { key: "ArrowDown" });
    expect(row("b")).toHaveFocus();
    fireEvent.keyDown(row("b"), { key: "j" });
    fireEvent.keyDown(row("c"), { key: "j" });
    expect(row("c")).toHaveFocus();
    fireEvent.keyDown(row("c"), { key: "k" });
    expect(row("b")).toHaveFocus();
    fireEvent.keyDown(row("b"), { key: "Home" });
    expect(row("a")).toHaveFocus();
    fireEvent.keyDown(row("a"), { key: "End" });
    expect(row("c")).toHaveFocus();
    expect(row("c").tabIndex).toBe(0);
    expect(row("a").tabIndex).toBe(-1);
  });

  it("ignores keys from other elements, modified keys and IME composition", () => {
    render(<Harness ids={["a", "b"]} />);
    act(() => row("a").focus());
    fireEvent.keyDown(screen.getByTestId("child-a"), { key: "j" });
    fireEvent.keyDown(row("a"), { key: "j", ctrlKey: true });
    fireEvent.keyDown(row("a"), { key: "j", keyCode: 229 });
    fireEvent.keyDown(row("a"), { key: "j", isComposing: true });
    expect(row("a")).toHaveFocus();
  });

  it("does nothing when disabled and leaves every row tabbable", () => {
    render(<Harness ids={["a", "b"]} enabled={false} />);
    act(() => row("a").focus());
    fireEvent.keyDown(row("a"), { key: "j" });
    expect(row("a")).toHaveFocus();
    expect(row("b").tabIndex).toBe(0);
  });

  it("announces against the sequence total when questions and plans follow the rows", () => {
    render(<Harness ids={["a", "b"]} total={5} />);
    act(() => row("b").focus());
    act(() => { jest.advanceTimersByTime(400); });
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("Item 2 of 5");
  });

  it("announces once after a burst of steps", () => {
    render(<Harness ids={["a", "b", "c", "d", "e", "f", "g"]} />);
    act(() => row("a").focus());
    for (const id of ["a", "b", "c", "d", "e", "f"]) fireEvent.keyDown(row(id), { key: "j" });
    act(() => { jest.advanceTimersByTime(399); });
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("");
    act(() => { jest.advanceTimersByTime(1); });
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("Item 7 of 7");
  });

  it("retargets the tab stop to the row now at the same position and announces Resolved elsewhere", () => {
    const { rerender } = render(<Harness ids={["a", "b", "c", "d", "e"]} />);
    act(() => row("c").focus());
    rerender(<Harness ids={["a", "b", "d", "e"]} />);
    expect(row("d").tabIndex).toBe(0);
    // Focus restore moves focus to the replacement row; its position message must keep the note.
    act(() => row("d").focus());
    act(() => { jest.advanceTimersByTime(400); });
    expect(screen.getByTestId("queue-live-region")).toHaveTextContent("Resolved elsewhere. Item 3 of 4");
  });

  it("uses mounted rows for the tab stop and step order when some ids are not rendered", () => {
    render(<Harness ids={["x", "a", "b"]} hidden={["x"]} />);
    expect(row("a").tabIndex).toBe(0);
    act(() => row("a").focus());
    fireEvent.keyDown(row("a"), { key: "j" });
    fireEvent.keyDown(row("b"), { key: "j" });
    expect(row("b")).toHaveFocus();
  });

  it("clamps retargeting when the last row is removed", () => {
    const { rerender } = render(<Harness ids={["a", "b", "c"]} />);
    act(() => row("c").focus());
    rerender(<Harness ids={["a", "b"]} />);
    expect(row("b").tabIndex).toBe(0);
  });
});

describe("useRovingRows rows removed by this operator", () => {
  it("retargets the tab stop but does not announce Resolved elsewhere", () => {
    const acted = (id: string) => id === "b";
    const { rerender } = render(<Harness ids={["a", "b", "c"]} acted={acted} />);
    act(() => row("b").focus());
    rerender(<Harness ids={["a", "c"]} acted={acted} />);
    act(() => { jest.advanceTimersByTime(500); });
    expect(screen.getByTestId("queue-live-region")).not.toHaveTextContent("Resolved elsewhere");
    expect(row("c").tabIndex).toBe(0);
  });
});
