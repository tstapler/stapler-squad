import { act, fireEvent, render, renderHook, screen } from "@testing-library/react";
import { QueueUndoSnackbar } from "../QueueUndoSnackbar";
import { COPY } from "../queueFeedback";
import { skipNoticeText, UNDO_WINDOW_MS, useSkipUndo } from "../useSkipUndo";

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

const setup = (queued: string[] = ["a", "b", "c"], commit = jest.fn().mockResolvedValue({ failed: [] })) => {
  const hook = renderHook(() => useSkipUndo({ commit, isQueued: (id) => queued.includes(id) }));
  return { ...hook, commit };
};

describe("useSkipUndo", () => {
  it("hides the rows at once but writes nothing until the undo window ends", async () => {
    const { result, commit } = setup();
    act(() => result.current.skip(["a"]));
    expect([...result.current.hiddenIds]).toEqual(["a"]);
    expect(result.current.notice).toEqual({ kind: "skipped", count: 1 });
    act(() => { jest.advanceTimersByTime(UNDO_WINDOW_MS - 1); });
    expect(commit).not.toHaveBeenCalled();
    await act(async () => { jest.advanceTimersByTime(1); });
    expect(commit).toHaveBeenCalledWith(["a"]);
  });

  it("ends the Undo offer when the commit starts and keeps a newer batch's notice when the old commit settles", async () => {
    let settleFirst: (v: { failed: string[] }) => void = () => {};
    const commit = jest.fn()
      .mockImplementationOnce(() => new Promise((r) => { settleFirst = r; }))
      .mockResolvedValue({ failed: [] });
    const { result } = setup(["a", "b"], commit);
    act(() => result.current.skip(["a"]));
    await act(async () => { jest.advanceTimersByTime(UNDO_WINDOW_MS); });
    expect(result.current.canUndo).toBe(false);
    act(() => result.current.skip(["b"]));
    await act(async () => { settleFirst({ failed: [] }); });
    expect(result.current.notice).toEqual({ kind: "skipped", count: 1 });
    expect(result.current.canUndo).toBe(true);
  });

  it("keeps the undo window at least 5 s", () => {
    expect(UNDO_WINDOW_MS).toBeGreaterThanOrEqual(5000);
  });

  it("undo restores the rows and never writes", async () => {
    const { result, commit } = setup();
    act(() => result.current.skip(["a", "b"]));
    act(() => result.current.undo());
    expect(result.current.hiddenIds.size).toBe(0);
    expect(result.current.notice).toBeNull();
    await act(async () => { jest.advanceTimersByTime(UNDO_WINDOW_MS * 2); });
    expect(commit).not.toHaveBeenCalled();
  });

  it("says it cannot undo when every skipped item was resolved elsewhere meanwhile", () => {
    const { result } = setup([]);
    act(() => result.current.skip(["a"]));
    act(() => result.current.undo());
    expect(result.current.notice).toEqual({ kind: "cannotUndo" });
    expect(skipNoticeText({ kind: "cannotUndo" })).toBe(COPY.cannotUndo);
  });

  it("a second skip commits the first batch immediately instead of dropping it", async () => {
    const { result, commit } = setup();
    act(() => result.current.skip(["a"]));
    await act(async () => { result.current.skip(["b"]); });
    expect(commit).toHaveBeenCalledWith(["a"]);
    expect(commit).toHaveBeenCalledTimes(1);
    expect(result.current.hiddenIds.has("b")).toBe(true);
  });

  it("unmount commits the pending batch", () => {
    const { result, commit, unmount } = setup();
    act(() => result.current.skip(["a"]));
    unmount();
    expect(commit).toHaveBeenCalledWith(["a"]);
  });

  it("a hidden page commits the pending batch", () => {
    const { result, commit } = setup();
    act(() => result.current.skip(["a"]));
    const visibility = jest.spyOn(document, "visibilityState", "get").mockReturnValue("hidden");
    try {
      act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    } finally {
      visibility.mockRestore();
    }
    expect(commit).toHaveBeenCalledWith(["a"]);
  });

  it("returns refused ids to the list and reports the partial failure", async () => {
    const commit = jest.fn().mockResolvedValue({ failed: ["b"] });
    const { result } = setup(["a", "b"], commit);
    act(() => result.current.skip(["a", "b"]));
    await act(async () => { jest.advanceTimersByTime(UNDO_WINDOW_MS); });
    expect(result.current.hiddenIds.has("b")).toBe(false);
    expect(result.current.notice).toEqual({ kind: "partial", failed: 1 });
  });
});

describe("QueueUndoSnackbar", () => {
  const onUndo = jest.fn();
  beforeEach(() => onUndo.mockClear());

  it("undoes on Ctrl+Z but not a bare z, and not while typing", () => {
    render(<><input data-testid="field" /><QueueUndoSnackbar notice={{ kind: "skipped", count: 1 }} canUndo onUndo={onUndo} onDismiss={jest.fn()} /></>);
    fireEvent.keyDown(window, { key: "z" });
    expect(onUndo).not.toHaveBeenCalled();
    fireEvent.keyDown(window, { key: "z", ctrlKey: true });
    expect(onUndo).toHaveBeenCalledTimes(1);
    fireEvent.keyDown(screen.getByTestId("field"), { key: "z", ctrlKey: true });
    expect(onUndo).toHaveBeenCalledTimes(1);
  });

  it("ignores z when there is nothing to undo, and shows a dismiss button instead", () => {
    const onDismiss = jest.fn();
    render(<QueueUndoSnackbar notice={{ kind: "elsewhere", count: 1 }} canUndo={false} onUndo={onUndo} onDismiss={onDismiss} />);
    fireEvent.keyDown(window, { key: "z" });
    expect(onUndo).not.toHaveBeenCalled();
    expect(screen.getByRole("status")).toHaveTextContent(COPY.resolvedElsewhere);
    fireEvent.click(screen.getByLabelText("Dismiss message"));
    expect(onDismiss).toHaveBeenCalled();
  });

  it("shows no bar without a notice but keeps an empty live region mounted for later announcements", () => {
    render(<QueueUndoSnackbar notice={null} canUndo={false} onUndo={onUndo} onDismiss={jest.fn()} />);
    expect(screen.queryByTestId("queue-snackbar")).toBeNull();
    expect(screen.getByRole("status")).toHaveTextContent("");
  });
});
