import { useRef } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { usePaneEscape } from "../usePaneEscape";

function Harness({ onClose, enabled = true }: { onClose: () => void; enabled?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  usePaneEscape(enabled, onClose, ref);
  return (
    <>
      <button>row</button>
      <div ref={ref} role="dialog" aria-label="detail">
        <button>inside</button>
        <textarea aria-label="terminal" />
      </div>
      <div role="dialog" aria-label="nested"><button>nested button</button></div>
    </>
  );
}

describe("usePaneEscape", () => {
  it("closes on Escape from a button inside the detail's own dialog", () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    fireEvent.keyDown(screen.getByRole("button", { name: "inside" }), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("closes on Escape from the list row that opened the pane", () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    fireEvent.keyDown(screen.getByRole("button", { name: "row" }), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("leaves Escape to a focused terminal textarea", () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    fireEvent.keyDown(screen.getByLabelText("terminal"), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
  });

  it("leaves Escape to a nested dialog (help) while the pane is open", () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    fireEvent.keyDown(screen.getByRole("button", { name: "nested button" }), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
  });
});
