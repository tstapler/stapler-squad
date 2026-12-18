import { useRef } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { useSuppressTouchTerminalFocus } from "../useSuppressTouchTerminalFocus";

function Harness({ enabled = true }: { enabled?: boolean }) {
  const ref = useRef<HTMLDivElement>(null);
  useSuppressTouchTerminalFocus(ref, enabled);
  return (
    <>
      <button>row</button>
      <button disabled>dead</button>
      <div ref={ref}>
        <button>Terminal tab</button>
        <div className="xterm"><textarea aria-label="terminal" /></div>
      </div>
    </>
  );
}

describe("useSuppressTouchTerminalFocus", () => {
  it("hands focus back to the element that had it when the terminal grabs focus uninvited", () => {
    render(<Harness />);
    const row = screen.getByRole("button", { name: "row" });
    row.focus();
    screen.getByLabelText("terminal").focus();
    expect(row).toHaveFocus();
  });

  it("lets a click inside the terminal focus it", () => {
    render(<Harness />);
    screen.getByRole("button", { name: "row" }).focus();
    fireEvent.pointerDown(screen.getByLabelText("terminal"));
    screen.getByLabelText("terminal").focus();
    expect(screen.getByLabelText("terminal")).toHaveFocus();
  });

  it("treats a press on any control inside the detail (the Terminal tab) as intent", () => {
    render(<Harness />);
    const tab = screen.getByRole("button", { name: "Terminal tab" });
    fireEvent.pointerDown(tab);
    screen.getByLabelText("terminal").focus();
    expect(screen.getByLabelText("terminal")).toHaveFocus();
  });

  it("treats a keydown inside the detail as intent", () => {
    render(<Harness />);
    fireEvent.keyDown(screen.getByRole("button", { name: "Terminal tab" }), { key: "Enter" });
    screen.getByLabelText("terminal").focus();
    expect(screen.getByLabelText("terminal")).toHaveFocus();
  });

  it("does not blur the terminal when focus came from an element that cannot take it back", () => {
    render(<Harness />);
    const term = screen.getByLabelText("terminal");
    const dead = screen.getByRole("button", { name: "dead" });
    term.dispatchEvent(new FocusEvent("focusin", { bubbles: true, relatedTarget: dead }));
    expect(term).not.toHaveFocus(); // never focused; blur must not have thrown or stolen focus
    term.focus();
    expect(term).toHaveFocus();
  });

  it("does nothing when disabled", () => {
    render(<Harness enabled={false} />);
    screen.getByRole("button", { name: "row" }).focus();
    screen.getByLabelText("terminal").focus();
    expect(screen.getByLabelText("terminal")).toHaveFocus();
  });
});
