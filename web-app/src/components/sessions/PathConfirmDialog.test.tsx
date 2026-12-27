import { useState } from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";
import { PathConfirmDialog } from "./PathConfirmDialog";

const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

function renderDialog() {
  const onCancel = jest.fn();
  const onConfirm = jest.fn();
  const view = render(<PathConfirmDialog path="/tmp/new" onCancel={onCancel} onConfirm={onConfirm} />);
  return { ...view, onCancel, onConfirm };
}

describe("PathConfirmDialog", () => {
  it("renders into document.body, outside the Omnibar's own DOM, as a named modal dialog", () => {
    const { container } = renderDialog();
    expect(container).toBeEmptyDOMElement();
    const dialog = screen.getByTestId("path-confirm-dialog");
    expect(document.body).toContainElement(dialog);
    expect(screen.getByRole("dialog", { name: "Create directory?" })).toBe(dialog);
    expect(dialog).toHaveAttribute("aria-modal", "true");
  });

  it("shows the path and routes Cancel and Create & Open to their handlers", () => {
    const { onCancel, onConfirm } = renderDialog();
    expect(screen.getByText("/tmp/new")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    fireEvent.click(screen.getByRole("button", { name: "Create & Open" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("starts focus on a button inside the dialog and cancels on Escape", () => {
    const { onCancel } = renderDialog();
    expect(screen.getByTestId("path-confirm-dialog")).toContainElement(document.activeElement as HTMLElement);
    fireEvent.keyDown(screen.getByTestId("path-confirm-dialog"), { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
  });

  it("restores focus to the opener when it closes", async () => {
    function Harness() {
      const [open, setOpen] = useState(false);
      return (
        <>
          <button onClick={() => setOpen(true)}>{/* analytics-exempt */}open</button>
          {open && <PathConfirmDialog path="/tmp/new" onCancel={() => setOpen(false)} onConfirm={() => setOpen(false)} />}
        </>
      );
    }
    render(<Harness />);
    const opener = screen.getByText("open");
    opener.focus();
    fireEvent.click(opener);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await settle();
    expect(opener).toHaveFocus();
  });
});
