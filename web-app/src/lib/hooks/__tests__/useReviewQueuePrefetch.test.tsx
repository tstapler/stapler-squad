import { act, renderHook } from "@testing-library/react";
import { useReviewQueuePrefetch } from "../useReviewQueuePrefetch";
import { forgetHandshakeSizeForTest, rememberHandshakeSize } from "@/lib/terminal/handshakeDims";

const mockOpen = jest.fn<Promise<void>, [string, { cols: number; rows: number }, AbortSignal]>();
jest.mock("@/lib/terminal/openPrewarmStream", () => ({
  openPrewarmStream: (...args: [string, { cols: number; rows: number }, AbortSignal]) => mockOpen(...args),
}));
const mockWarmRuntime = jest.fn();
jest.mock("@/lib/terminal/runtimeWarmup", () => ({ warmReviewQueueRuntime: () => mockWarmRuntime() }));

let readyListener: ((id: string) => void) | null = null;
jest.mock("@/lib/telemetry/selectToReady", () => ({
  selectToReady: { onReady: (l: (id: string) => void) => { readyListener = l; return () => { readyListener = null; }; } },
}));

const IDS = ["a", "b", "c", "d", "e"];
const settle = () => act(async () => { await new Promise((r) => setTimeout(r, 0)); });
const opened = () => mockOpen.mock.calls.map((c) => c[0]);

beforeEach(() => {
  mockOpen.mockReset();
  mockOpen.mockImplementation(() => Promise.resolve());
  mockWarmRuntime.mockReset();
  jest.spyOn(console, "debug").mockImplementation(() => {});
  readyListener = null;
  rememberHandshakeSize(120, 40);
});

describe("useReviewQueuePrefetch", () => {
  it("prefetch_should_DoNothing_When_CapIsZero", async () => {
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: null, cap: 0 }));
    await settle();
    expect(mockOpen).not.toHaveBeenCalled();
    expect(mockWarmRuntime).not.toHaveBeenCalled();
  });

  it("prefetch_should_WarmRuntimeAndQueueHead_When_NothingIsOpen", async () => {
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: null, cap: 2 }));
    await settle();
    expect(mockWarmRuntime).toHaveBeenCalledTimes(1);
    expect(opened()).toEqual(["a", "b"]);
  });

  it("prefetch_should_WaitForTheOpenItemsFirstPaint_BeforeWarmingNeighbours", async () => {
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: "c", cap: 2 }));
    await settle();
    expect(mockOpen).not.toHaveBeenCalled();
    act(() => readyListener?.("c"));
    await settle();
    expect(opened()).toEqual(["d", "e", "b"]);
  });

  it("prefetch_should_IgnoreAReadyEventForAnotherItem", async () => {
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: "c", cap: 2 }));
    act(() => readyListener?.("a"));
    await settle();
    expect(mockOpen).not.toHaveBeenCalled();
  });

  it("prefetch_should_AbortInFlightWarms_When_TheSelectionChanges", async () => {
    let signal: AbortSignal | undefined;
    mockOpen.mockImplementationOnce((_id, _size, s) => new Promise<void>((_res, rej) => {
      signal = s;
      s.addEventListener("abort", () => rej(new Error("aborted")));
    }));
    const { rerender } = renderHook((p: { sel: string }) => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: p.sel, cap: 2 }), { initialProps: { sel: "c" } });
    act(() => readyListener?.("c"));
    await settle();
    expect(signal?.aborted).toBe(false);
    rerender({ sel: "d" });
    await settle();
    expect(signal?.aborted).toBe(true);
  });

  it("prefetch_should_WaitForANewPaint_When_ARevisitedItemWasReadyBefore", async () => {
    mockOpen.mockRejectedValue(new Error("fail"));
    const { rerender } = renderHook((p: { sel: string }) => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: p.sel, cap: 2 }), { initialProps: { sel: "c" } });
    act(() => readyListener?.("c"));
    await settle();
    rerender({ sel: "e" });
    await settle();
    mockOpen.mockClear();
    rerender({ sel: "c" });
    await settle();
    expect(mockOpen).not.toHaveBeenCalled();
  });

  it("prefetch_should_NotWarmAnything_When_NoHandshakeSizeIsKnownYet", async () => {
    forgetHandshakeSizeForTest();
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: null, cap: 2 }));
    await settle();
    expect(mockOpen).not.toHaveBeenCalled();
  });

  it("prefetch_should_SendTheLastHandshakeSize", async () => {
    rememberHandshakeSize(137, 41);
    renderHook(() => useReviewQueuePrefetch({ sessionIds: IDS, selectedId: null, cap: 1 }));
    await settle();
    expect(mockOpen.mock.calls[0][1]).toEqual({ cols: 137, rows: 41 });
  });
});
