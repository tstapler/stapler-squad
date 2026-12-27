import React, { createRef } from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import type { Session } from "@/gen/session/v1/types_pb";
import { DeleteSessionConfirmModal } from "../DeleteSessionConfirmModal";

const target = { id: "s1", title: "My session" } as unknown as Session;

describe("DeleteSessionConfirmModal", () => {
  it("focuses Cancel first, closes on Escape and returns focus to the given element", async () => {
    const returnRef = createRef<HTMLButtonElement>();
    const onCancel = jest.fn();
    function Harness({ open }: { open: boolean }) {
      return (
        <>
          {// analytics-exempt
          <button ref={returnRef}>row</button>}
          {open && <DeleteSessionConfirmModal target={target} returnFocusRef={returnRef} onCancel={onCancel} onConfirm={jest.fn()} />}
        </>
      );
    }
    const view = render(<Harness open />);
    expect(screen.getByRole("alertdialog", { name: "Delete Session" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus();
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
    view.rerender(<Harness open={false} />);
    await waitFor(() => expect(returnRef.current).toHaveFocus());
  });

  it("cancels, then deletes the target on Delete", async () => {
    const onCancel = jest.fn();
    const onConfirm = jest.fn().mockResolvedValue(undefined);
    render(<DeleteSessionConfirmModal target={target} returnFocusRef={createRef()} onCancel={onCancel} onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(onCancel).toHaveBeenCalled();
    await waitFor(() => expect(onConfirm).toHaveBeenCalledWith("s1"));
  });
});
