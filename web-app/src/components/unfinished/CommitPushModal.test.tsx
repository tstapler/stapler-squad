import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { CommitPushModal } from "./CommitPushModal";

const quickCommitPush = jest.fn();

jest.mock("@connectrpc/connect", () => ({
  createClient: () => ({
    quickCommitPush: (...args: unknown[]) => quickCommitPush(...args),
  }),
}));
jest.mock("@connectrpc/connect-web", () => ({
  createConnectTransport: jest.fn().mockReturnValue({}),
}));

describe("CommitPushModal", () => {
  beforeEach(() => {
    quickCommitPush.mockReset();
  });

  it("CommitPushModal_should_startFocusInTheDialogAndPullItBackWhenItLeaves", async () => {
    render(
      <>
        <button type="button" data-testid="behind">behind</button>
        <CommitPushModal repoPath="/repo" branch="main" onClose={jest.fn()} />
      </>,
    );

    expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement);
    screen.getByTestId("behind").focus();
    await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));
  });

  it("CommitPushModal_should_closeOnBackdropPress_When_NotPushing", async () => {
    const onClose = jest.fn();
    render(<CommitPushModal repoPath="/repo" branch="main" onClose={onClose} />);
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("CommitPushModal_should_ignoreEscapeAndBackdrop_When_PushInFlight", async () => {
    quickCommitPush.mockReturnValue(new Promise(() => {}));
    const onClose = jest.fn();
    render(<CommitPushModal repoPath="/repo" branch="main" onClose={onClose} />);
    fireEvent.change(screen.getByLabelText("Commit message"), { target: { value: "fix: something" } });
    fireEvent.click(screen.getByRole("button", { name: /stage all, commit, and push/i }));
    await waitFor(() => expect(screen.getByRole("button", { name: /stage all, commit, and push/i })).toHaveTextContent("Pushing"));

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(document.body);
    expect(onClose).not.toHaveBeenCalled();
  });

  it("CommitPushModal_should_submitOnCtrlEnter_And_closeOnEscape_When_ExistingHandlersInvoked", async () => {
    quickCommitPush.mockResolvedValue({ success: true });
    const onClose = jest.fn();

    render(<CommitPushModal repoPath="/repo" branch="main" onClose={onClose} />);

    const textarea = screen.getByLabelText("Commit message");
    fireEvent.change(textarea, { target: { value: "fix: something" } });

    fireEvent.keyDown(textarea, { key: "Enter", ctrlKey: true });
    await waitFor(() => expect(quickCommitPush).toHaveBeenCalledTimes(1));
    await waitFor(() => expect(onClose).toHaveBeenCalledTimes(1));

    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(2);
  });
});
