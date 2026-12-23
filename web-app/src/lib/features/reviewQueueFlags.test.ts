import { act, renderHook, waitFor } from "@testing-library/react";
import type { FeatureFlag } from "@/gen/session/v1/session_pb";
import { resolveReviewQueueFlags, useReviewQueueFlags } from "./reviewQueueFlags";

let mockFlags: FeatureFlag[] | null = null;
let mockFail = false;
jest.mock("./flagStore", () => ({
  ...jest.requireActual("./flagStore"),
  loadFlags: () => (mockFail ? Promise.reject(new Error("rpc down")) : Promise.resolve(mockFlags ?? [])),
  peekFlags: () => mockFlags,
  subscribeFlags: () => () => {},
}));

const flags = (on: string[]) =>
  on.map((name) => ({ name, enabled: true, description: "", statusDetail: "", scopes: [] })) as unknown as FeatureFlag[];
const DENSE = "review_queue_dense_layout";
const PREFETCH = "review_queue_prefetch";

describe("resolveReviewQueueFlags", () => {
  it("resolve_should_ReturnLegacyOff_When_FlagsUnavailableOrEmpty", () => {
    const off = { density: "legacy", prefetchCap: 0 };
    expect(resolveReviewQueueFlags(null)).toEqual(off);
    expect(resolveReviewQueueFlags(undefined)).toEqual(off);
    expect(resolveReviewQueueFlags([])).toEqual(off);
  });

  it("resolve_should_KeepPrefetchCapZero_When_PrefetchOff", () => {
    expect(resolveReviewQueueFlags(flags(["terminal_ws_pool"])).prefetchCap).toBe(0);
  });

  it("resolve_should_CapPrefetchAtOne_When_TerminalWsPoolOff", () => {
    expect(resolveReviewQueueFlags(flags([PREFETCH])).prefetchCap).toBe(1);
  });

  it("resolve_should_CapPrefetchAtTwo_When_PoolOn", () => {
    expect(resolveReviewQueueFlags(flags([PREFETCH, "terminal_ws_pool"])).prefetchCap).toBe(2);
  });

  it("resolve_should_CapPrefetchAtOne_When_UserDisablesThePoolLocally", () => {
    localStorage.setItem("ssq:terminal-pool-size", "0");
    try {
      expect(resolveReviewQueueFlags(flags([PREFETCH, "terminal_ws_pool"])).prefetchCap).toBe(1);
    } finally {
      localStorage.removeItem("ssq:terminal-pool-size");
    }
  });

  it("resolve_should_ReadDensityIndependently_When_OtherFlagsVary", () => {
    expect(resolveReviewQueueFlags(flags([DENSE])).density).toBe("dense");
    expect(resolveReviewQueueFlags(flags([PREFETCH])).density).toBe("legacy");
  });

  it("resolve_should_ConformToRules_When_AnyFlagCombination", () => {
    for (let mask = 0; mask < 4; mask++) {
      const on = [DENSE, PREFETCH].filter((_, i) => mask & (1 << i));
      const r = resolveReviewQueueFlags(flags(on));
      expect(r.density).toBe(on.includes(DENSE) ? "dense" : "legacy");
      expect(r.prefetchCap).toBe(on.includes(PREFETCH) ? 1 : 0);
    }
  });
});

describe("useReviewQueueFlags", () => {
  beforeEach(() => { mockFlags = null; mockFail = false; });

  it("hook_should_ReadLegacy_When_FlagRpcUnreachable", async () => {
    mockFail = true;
    const { result } = renderHook(() => useReviewQueueFlags());
    await Promise.resolve();
    expect(result.current).toEqual({ density: "legacy", prefetchCap: 0 });
  });

  it("hook_should_ReturnDense_When_FlagsLoad", async () => {
    mockFlags = flags([DENSE]);
    const { result } = renderHook(() => useReviewQueueFlags());
    await waitFor(() => expect(result.current.density).toBe("dense"));
  });
});

describe("useReviewQueueFlags live updates", () => {
  beforeEach(() => { mockFlags = null; mockFail = false; });

  it("hook_should_ApplyFlippedFlag_When_TabBecomesVisible", async () => {
    mockFlags = flags([]);
    const { result } = renderHook(() => useReviewQueueFlags());
    await waitFor(() => expect(result.current.density).toBe("legacy"));
    mockFlags = flags([DENSE]);
    act(() => { document.dispatchEvent(new Event("visibilitychange")); });
    await waitFor(() => expect(result.current.density).toBe("dense"));
  });

  it("hook_should_HoldDensity_When_ItemOpenThenApplyOnClose", async () => {
    mockFlags = flags([]);
    const { result, rerender } = renderHook(({ hold }) => useReviewQueueFlags(hold), { initialProps: { hold: true } });
    await waitFor(() => expect(result.current.density).toBe("legacy"));
    mockFlags = flags([DENSE, PREFETCH]);
    act(() => { window.dispatchEvent(new Event("focus")); });
    await waitFor(() => expect(result.current.prefetchCap).toBe(1)); // prefetch applies live
    expect(result.current.density).toBe("legacy"); // layout waits for the detail to close
    rerender({ hold: false });
    expect(result.current.density).toBe("dense");
  });
});

describe("useReviewQueueFlags first load while held", () => {
  it("hook_should_NotHoldTheFirstLoad_When_ItemAlreadyOpen", async () => {
    mockFlags = flags([DENSE]);
    const { result } = renderHook(() => useReviewQueueFlags(true));
    await waitFor(() => expect(result.current.density).toBe("dense"));
  });
});
