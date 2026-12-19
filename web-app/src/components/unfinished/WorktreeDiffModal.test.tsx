import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { WorktreeDiffModal } from "./WorktreeDiffModal";

const getWorktreeDiff = jest.fn();

jest.mock("@connectrpc/connect", () => ({
  createClient: () => ({
    getWorktreeDiff: (...args: unknown[]) => getWorktreeDiff(...args),
  }),
}));
jest.mock("@connectrpc/connect-web", () => ({
  createConnectTransport: jest.fn().mockReturnValue({}),
}));

describe("WorktreeDiffModal", () => {
  beforeEach(() => {
    getWorktreeDiff.mockReset();
  });

  it("WorktreeDiffModal_should_startFocusOnCloseButtonAndKeepItInside", async () => {
    getWorktreeDiff.mockReturnValue(new Promise(() => {})); // stays loading

    render(
      <>
        <button type="button" data-testid="behind">behind</button>
        <WorktreeDiffModal repoPath="/repo" branch="main" repoName="my-repo" onClose={jest.fn()} />
      </>,
    );

    expect(screen.getByRole("button", { name: /close diff/i })).toHaveFocus();
    screen.getByTestId("behind").focus();
    await waitFor(() => expect(screen.getByRole("dialog")).toContainElement(document.activeElement as HTMLElement));
  });

  it("WorktreeDiffModal_should_renderDiffControls_When_FetchResolves", async () => {
    getWorktreeDiff.mockResolvedValue({
      diffStats: { content: ["diff --git a/foo.txt b/foo.txt", "+++ b/foo.txt", "@@ -1,1 +1,2 @@", " context line", "+added line"].join("\n"), added: 1, removed: 0 },
      error: "",
    });

    render(<WorktreeDiffModal repoPath="/repo" branch="main" repoName="my-repo" onClose={jest.fn()} />);

    expect(await screen.findByRole("button", { name: "Split" })).toBeInTheDocument();
  });

  it("WorktreeDiffModal_should_callOnClose_When_BackdropPressed", async () => {
    getWorktreeDiff.mockReturnValue(new Promise(() => {}));
    const onClose = jest.fn();
    render(<WorktreeDiffModal repoPath="/repo" branch="main" repoName="my-repo" onClose={onClose} />);
    await act(async () => { await new Promise((r) => setTimeout(r, 0)); });
    fireEvent.pointerDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("WorktreeDiffModal_should_callOnClose_When_EscapePressed", () => {
    getWorktreeDiff.mockReturnValue(new Promise(() => {}));
    const onClose = jest.fn();

    render(<WorktreeDiffModal repoPath="/repo" branch="main" repoName="my-repo" onClose={onClose} />);

    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
