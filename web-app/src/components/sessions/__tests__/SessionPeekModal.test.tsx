import { act, fireEvent, render, screen } from "@testing-library/react";
import { SessionPeekModal } from "../SessionPeekModal";

jest.mock("../SessionDetail", () => ({
  SessionDetail: ({ onClose }: { onClose: () => void }) => (
    <div data-testid="detail">
      <button type="button" onClick={onClose}>{/* analytics-exempt */}detail-close</button>
    </div>
  ),
}));

const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });
const session = { id: "s1", title: "Peeked session" } as never;

describe("SessionPeekModal on ModalFrame", () => {
  it("opens as a modal named by the session title, wrapping the embedded detail", () => {
    render(<SessionPeekModal session={session} onClose={jest.fn()} />);
    const dialog = screen.getByRole("dialog", { name: "Peeked session" });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(dialog).toContainElement(screen.getByTestId("detail"));
  });

  it("calls onClose once on Escape (the capture handler keeps the terminal and Radix from a second call)", () => {
    const onClose = jest.fn();
    render(<SessionPeekModal session={session} onClose={onClose} />);
    fireEvent.keyDown(screen.getByTestId("detail"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("closes from the header button and on a backdrop press", async () => {
    const onClose = jest.fn();
    render(<SessionPeekModal session={session} onClose={onClose} />);
    await settle();
    fireEvent.click(screen.getByRole("button", { name: "Close peek modal" }));
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.pointerDown(screen.getByTestId("detail"));
    expect(onClose).toHaveBeenCalledTimes(1);
    fireEvent.pointerDown(screen.getByTestId("session-peek-overlay"));
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});
