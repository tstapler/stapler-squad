import { createRef } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { SessionActionDialog } from "../SessionActionDialog";

const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });

function renderInCard(props: Partial<React.ComponentProps<typeof SessionActionDialog>> = {}) {
  const onCardClick = jest.fn();
  const onClose = jest.fn();
  const restore = createRef<HTMLButtonElement>();
  render(
    <div onClick={onCardClick}>
      <button ref={restore}>overflow</button>
      <SessionActionDialog title="Delete Session" onClose={onClose} restoreFocusRef={restore} role="alertdialog" {...props}>
        <p>Sure?</p>
        <button>Delete</button>
      </SessionActionDialog>
    </div>,
  );
  return { onCardClick, onClose, restore };
}

describe("SessionActionDialog", () => {
  it("is a named alertdialog that does not leak clicks to the clickable card around it", async () => {
    const { onCardClick } = renderInCard();
    await settle();
    expect(screen.getByRole("alertdialog", { name: "Delete Session" })).toBeInTheDocument();
    fireEvent.click(screen.getByText("Sure?"));
    fireEvent.click(screen.getByRole("button", { name: "Delete" }));
    expect(onCardClick).not.toHaveBeenCalled();
  });

  it("closes once on Escape (focus restore is covered by SessionActionsOverflow.focus.test)", async () => {
    const { onClose } = renderInCard();
    await settle();
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("does not leak keydown to the card around it", async () => {
    const onCardKey = jest.fn();
    render(
      <div onKeyDown={onCardKey}>
        <SessionActionDialog title="T" onClose={jest.fn()} restoreFocusRef={createRef()}>
          <input aria-label="field" />
        </SessionActionDialog>
      </div>,
    );
    await settle();
    fireEvent.keyDown(screen.getByLabelText("field"), { key: "F2" });
    expect(onCardKey).not.toHaveBeenCalled();
  });

  it("ignores Escape while a request is in flight", async () => {
    const { onClose } = renderInCard({ dismissible: false });
    await settle();
    fireEvent.keyDown(screen.getByRole("alertdialog"), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
  });
});
