import { useRef } from "react";
import { render, screen } from "@testing-library/react";
import { useSuppressTouchTerminalFocus } from "../useSuppressTouchTerminalFocus";

function Harness() {
  const ref = useRef<HTMLDivElement>(null);
  useSuppressTouchTerminalFocus(ref, true);
  return (
    <>
      <button>row</button>
      <div ref={ref}><div className="xterm"><textarea aria-label="terminal" /></div></div>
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
});
