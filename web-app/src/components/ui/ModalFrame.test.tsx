import React, { useRef, useState } from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { ModalFrame, ModalHeading, ModalBlurb } from "./ModalFrame";

jest.mock("./ModalFrame.css", () => ({
  frameOverlay: "overlay",
  frameSize: { sm: "size-sm", md: "size-md", lg: "size-lg", xl: "size-xl", full: "size-full" },
  frameVariant: { dialog: "v-dialog", sheet: "v-sheet", drawerRight: "v-drawer-right", drawerLeft: "v-drawer-left" },
}));

function Harness({ onClose = jest.fn(), ...props }: Partial<React.ComponentProps<typeof ModalFrame>> & { onClose?: () => void }) {
  return (
    <ModalFrame onClose={onClose} testIds={{ panel: "panel", overlay: "backdrop" }} {...props}>
      <ModalHeading>Title</ModalHeading>
      <input data-testid="first" />
      <button type="button">Second</button>
    </ModalFrame>
  );
}

describe("ModalFrame", () => {
  it("renders an aria-modal dialog named by its heading, portaled to body", () => {
    render(<Harness />);
    const dialog = screen.getByRole("dialog", { name: "Title" });
    expect(dialog.closest("body")).toBe(document.body);
    expect(dialog).toHaveAttribute("data-testid", "panel");
  });

  it("names the dialog from a hidden label and supports alertdialog", () => {
    render(<ModalFrame onClose={jest.fn()} label="Confirm" role="alertdialog"><button type="button">x</button></ModalFrame>);
    expect(screen.getByRole("alertdialog", { name: "Confirm" })).toBeInTheDocument();
  });

  it("closes on Escape", () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("closes on backdrop pointer down but not on a click inside the panel", async () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} />);
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(screen.getByTestId("first"));
    expect(onClose).not.toHaveBeenCalled();
    fireEvent.pointerDown(screen.getByTestId("backdrop"));
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("leaves Escape to an expanded combobox popup, then closes on the next Escape", () => {
    const onClose = jest.fn();
    const { rerender } = render(
      <ModalFrame onClose={onClose}>
        <ModalHeading>Title</ModalHeading>
        <input role="combobox" aria-controls="x" aria-label="path" aria-haspopup="listbox" aria-expanded="true" />
      </ModalFrame>
    );
    fireEvent.keyDown(screen.getByLabelText("path"), { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    rerender(
      <ModalFrame onClose={onClose}>
        <ModalHeading>Title</ModalHeading>
        <input role="combobox" aria-controls="x" aria-label="path" aria-haspopup="listbox" aria-expanded="false" />
      </ModalFrame>
    );
    fireEvent.keyDown(screen.getByLabelText("path"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("applies the full size class to a dialog", () => {
    render(<Harness size="full" />);
    expect(screen.getByRole("dialog").className).toContain("size-full");
  });

  it("ignores Escape and backdrop while dismissible is false", async () => {
    const onClose = jest.fn();
    render(<Harness onClose={onClose} dismissible={false} />);
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    fireEvent.pointerDown(screen.getByTestId("backdrop"));
    expect(onClose).not.toHaveBeenCalled();
  });

  it("focuses the first tabbable element, or initialFocusRef when given", () => {
    const { unmount } = render(<Harness />);
    expect(document.activeElement).toBe(screen.getByTestId("first"));
    unmount();
    function WithRef() {
      const ref = useRef<HTMLButtonElement>(null);
      return (
        <ModalFrame onClose={jest.fn()} label="L" focus={{ initial: ref }}>
          <input />
          <button type="button" ref={ref}>target</button>
        </ModalFrame>
      );
    }
    render(<WithRef />);
    expect(document.activeElement).toBe(screen.getByText("target"));
  });

  it("restores focus to the opener on close, or to returnFocusRef", async () => {
    function Opener({ useRefTarget }: { useRefTarget: boolean }) {
      const [open, setOpen] = useState(false);
      const other = useRef<HTMLButtonElement>(null);
      return (
        <>
          {// analytics-exempt
          <button type="button" onClick={() => setOpen(true)}>open</button>}
          <button type="button" ref={other}>other</button>
          {open && (
            <ModalFrame onClose={() => setOpen(false)} label="L" focus={{ restore: useRefTarget ? other : undefined }}>
              <button type="button">in</button>
            </ModalFrame>
          )}
        </>
      );
    }
    const first = render(<Opener useRefTarget={false} />);
    const opener = screen.getByText("open");
    opener.focus();
    fireEvent.click(opener);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(document.activeElement).toBe(opener));
    first.unmount();
    render(<Opener useRefTarget />);
    const o2 = screen.getByText("open");
    o2.focus();
    fireEvent.click(o2);
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(document.activeElement).toBe(screen.getByText("other")));
  });

  it("pulls focus back inside when it moves to the page behind", async () => {
    render(
      <>
        <button type="button" data-testid="behind">behind</button>
        <Harness />
      </>,
    );
    screen.getByTestId("behind").focus();
    await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));
  });

  it("locks body scroll while open and releases it on unmount", () => {
    const { unmount } = render(<Harness />);
    expect(document.body.hasAttribute("data-scroll-locked")).toBe(true);
    unmount();
    expect(document.body.hasAttribute("data-scroll-locked")).toBe(false);
  });

  it("applies the variant and size classes", () => {
    const { rerender } = render(<Harness size="lg" />);
    expect(screen.getByTestId("panel").className).toContain("v-dialog");
    expect(screen.getByTestId("panel").className).toContain("size-lg");
    rerender(<Harness variant="sheet" size="lg" />);
    expect(screen.getByTestId("panel").className).toContain("v-sheet");
    expect(screen.getByTestId("panel").className).not.toContain("size-lg");
    rerender(<Harness variant="drawer-left" />);
    expect(screen.getByTestId("panel").className).toContain("v-drawer-left");
    rerender(<Harness variant="drawer" />);
    expect(screen.getByTestId("panel").className).toContain("v-drawer-right");
  });

  it("wires a ModalBlurb as the description only when described", () => {
    render(
      <ModalFrame onClose={jest.fn()} label="L" described>
        <ModalBlurb>About</ModalBlurb>
      </ModalFrame>,
    );
    expect(screen.getByRole("dialog")).toHaveAccessibleDescription("About");
  });

  it("renders nothing when open is false", () => {
    render(<Harness open={false} />);
    expect(screen.queryByRole("dialog")).toBeNull();
  });
});
