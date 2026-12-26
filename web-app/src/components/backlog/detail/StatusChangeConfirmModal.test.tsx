import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { StatusChangeConfirmModal } from "./StatusChangeConfirmModal";

function setup(targetStatus: string, onConfirm = jest.fn().mockResolvedValue(undefined)) {
  const onCancel = jest.fn();
  render(<StatusChangeConfirmModal itemTitle="My item" targetStatus={targetStatus} recommendation="Because." onConfirm={onConfirm} onCancel={onCancel} />);
  return { onConfirm, onCancel };
}

describe("StatusChangeConfirmModal", () => {
  it("renders title, target status and recommendation in an alertdialog", () => {
    setup("done");
    const dialog = screen.getByRole("alertdialog");
    expect(dialog).toHaveTextContent('Move "My item" to done?');
    expect(dialog).toHaveTextContent("Because.");
    expect(screen.getByRole("button", { name: "Mark as Done" })).toBeInTheDocument();
  });

  it("labels the archived target as Archive", () => {
    setup("archived");
    expect(screen.getByRole("heading")).toHaveTextContent('Archive "My item"?');
    expect(screen.getByRole("button", { name: "Archive" })).toBeInTheDocument();
  });

  it("confirm calls onConfirm; cancel calls onCancel only", async () => {
    const { onConfirm, onCancel } = setup("review");
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Mark as review" }));
    await waitFor(() => expect(onConfirm).toHaveBeenCalledTimes(1));
  });

  it("shows the thrown message inline and re-enables the buttons", async () => {
    setup("done", jest.fn().mockRejectedValue(new Error("boom")));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("boom");
    expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
  });

  it("ignores Escape while busy", async () => {
    let release: () => void = () => {};
    const { onCancel } = setup("done", jest.fn().mockReturnValue(new Promise<void>((r) => (release = r))));
    fireEvent.click(screen.getByRole("button", { name: "Mark as Done" }));
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(onCancel).not.toHaveBeenCalled();
    release();
    await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled());
  });
});
