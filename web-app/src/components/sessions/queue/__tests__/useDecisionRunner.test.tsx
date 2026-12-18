import { Code, ConnectError } from "@connectrpc/connect";
import { act, renderHook } from "@testing-library/react";
import { COPY } from "../queueFeedback";
import { useDecisionRunner } from "../useDecisionRunner";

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
    expect(result.current.phaseFor("s1")).toEqual({ phase: "idle" });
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
    expect(result.current.phaseFor("s2")).toEqual({ phase: "idle" });
    await act(async () => { d.resolve(); await d.promise; });
  });
});
