import { Code, ConnectError } from "@connectrpc/connect";
import { act, renderHook } from "@testing-library/react";
import { COPY } from "../queueFeedback";
import { SENT_REARM_MS, decisionKey, useDecisionRunner } from "../useDecisionRunner";

function deferred() {
  let resolve!: () => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<void>((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

describe("useDecisionRunner", () => {
  it("is pending while in flight and ignores a second submit (no double send)", async () => {
    const d = deferred();
    const op = jest.fn(() => d.promise);
    const onDone = jest.fn();
    const { result } = renderHook(() => useDecisionRunner());
    act(() => { result.current.run("s1", op, onDone); result.current.run("s1", op, onDone); });
    expect(op).toHaveBeenCalledTimes(1);
    expect(result.current.phaseFor("s1")).toEqual({ phase: "pending" });
    await act(async () => { d.resolve(); await d.promise; });
    expect(onDone).toHaveBeenCalledTimes(1);
    expect(result.current.phaseFor("s1")).toEqual({ phase: "sent" });
  });

  it("keeps the item and offers retry after a failure, then succeeds on retry", async () => {
    const op = jest.fn().mockRejectedValueOnce(new Error("network down")).mockResolvedValueOnce(undefined);
    const onDone = jest.fn();
    const { result } = renderHook(() => useDecisionRunner());
    await act(async () => { result.current.run("s1", op, onDone); });
    expect(result.current.phaseFor("s1")).toEqual({ phase: "failed", message: COPY.couldNotSend });
    expect(onDone).not.toHaveBeenCalled();
    await act(async () => { result.current.retry("s1"); });
    expect(op).toHaveBeenCalledTimes(2);
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it("reads an already-resolved error as calm information and still completes the item", async () => {
    const onDone = jest.fn();
    const { result } = renderHook(() => useDecisionRunner());
    await act(async () => { result.current.run("s1", () => Promise.reject(new ConnectError("approval not found", Code.NotFound)), onDone); });
    expect(result.current.phaseFor("s1")).toEqual({ phase: "handled", message: COPY.alreadyHandled });
    expect(onDone).toHaveBeenCalledTimes(1);
  });

  it("tracks sessions independently", async () => {
    const d = deferred();
    const { result } = renderHook(() => useDecisionRunner());
    act(() => { result.current.run("s1", () => d.promise); });
    expect(result.current.phaseFor("s1")).toEqual({ phase: "pending" });
    expect(result.current.phaseFor("s2")).toEqual({ phase: "idle" });
    await act(async () => { d.resolve(); await d.promise; });
  });

  it("keys state per ask: a new approval on the same session starts idle and Retry never replays the old one", async () => {
    const oldOp = jest.fn().mockRejectedValue(new Error("down"));
    const newOp = jest.fn().mockResolvedValue(undefined);
    const { result } = renderHook(() => useDecisionRunner());
    const oldKey = decisionKey("s1", "appr-1");
    const newKey = decisionKey("s1", "appr-2");
    await act(async () => { result.current.run(oldKey, oldOp); });
    expect(result.current.phaseFor(oldKey).phase).toBe("failed");
    expect(result.current.phaseFor(newKey)).toEqual({ phase: "idle" });
    await act(async () => { result.current.run(newKey, newOp); });
    expect(newOp).toHaveBeenCalledTimes(1);
    expect(oldOp).toHaveBeenCalledTimes(1);
    await act(async () => { result.current.retry(newKey); });
    expect(oldOp).toHaveBeenCalledTimes(1);
  });

  it("re-arms the buttons if the item stays after a successful send", async () => {
    jest.useFakeTimers();
    try {
      const { result } = renderHook(() => useDecisionRunner());
      await act(async () => { result.current.run("s1", () => Promise.resolve()); });
      expect(result.current.phaseFor("s1")).toEqual({ phase: "sent" });
      act(() => { jest.advanceTimersByTime(SENT_REARM_MS); });
      expect(result.current.phaseFor("s1")).toEqual({ phase: "idle" });
    } finally {
      jest.useRealTimers();
    }
  });
});
