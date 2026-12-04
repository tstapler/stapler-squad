import { act, renderHook } from "@testing-library/react";
import { useSessionClock } from "../useSessionClock";

const T0 = new Date("2026-11-30T12:00:00Z");

function setup(expiresInSeconds: number | undefined, confirm = jest.fn().mockResolvedValue(false)) {
  const hook = renderHook((props: { seconds: number | undefined; key: number }) =>
    useSessionClock({ expiresInSeconds: props.seconds, anchorKey: props.key, confirm }),
  { initialProps: { seconds: expiresInSeconds, key: 1 } });
  return { ...hook, confirm };
}

function setVisibility(state: "visible" | "hidden") {
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
}

describe("useSessionClock", () => {
  beforeEach(() => {
    jest.useFakeTimers({ now: T0 });
    setVisibility("visible");
  });
  afterEach(() => {
    jest.useRealTimers();
  });

  it("useSessionClock_should_Report540_When_600SecondsStatusAnd60sAdvance", () => {
    const { result } = setup(600);

    act(() => void jest.advanceTimersByTime(60_000));

    expect(result.current.remainingSeconds).toBe(540);
    expect(result.current.warning).toBe("soon");
  });

  it("useSessionClock_should_RefetchBeforeReportingExpired_When_VisibilityChangeAfter5MinSuspend", async () => {
    const { result, confirm } = setup(240);
    expect(result.current.warning).toBe("soon");

    // A suspended tab runs no timers: jump the monotonic clock without ticking the interval.
    setVisibility("hidden");
    jest.setSystemTime(new Date(T0.getTime() + 300_000));
    const nowSpy = jest.spyOn(performance, "now").mockReturnValue(performance.now() + 300_000);
    setVisibility("visible");
    await act(async () => {
      document.dispatchEvent(new Event("visibilitychange"));
    });

    expect(confirm).toHaveBeenCalledTimes(1);
    expect(result.current.remainingSeconds).toBe(0);
    expect(result.current.warning).toBe("expired");
    nowSpy.mockRestore();
  });

  it("useSessionClock_should_NotReportExpired_When_ConfirmingRefetchIsStillAuthenticated", async () => {
    const confirm = jest.fn().mockResolvedValue(true);
    const { result } = setup(2, confirm);

    await act(async () => void jest.advanceTimersByTime(3000));

    expect(confirm).toHaveBeenCalledTimes(1);
    expect(result.current.warning).toBe("imminent");
  });

  it("useSessionClock_should_IgnoreSystemClockJump_When_DateNowShiftedButPerformanceNowNot", () => {
    const { result } = setup(600);

    act(() => {
      jest.setSystemTime(new Date(T0.getTime() + 3_600_000));
      jest.advanceTimersByTime(1000);
    });

    expect(result.current.remainingSeconds).toBe(599);
  });

  it("useSessionClock_should_RecomputeLocallyWithoutNetwork_When_TimerTicks", () => {
    const fetchSpy = jest.fn();
    global.fetch = fetchSpy as unknown as typeof fetch;
    const { result, confirm } = setup(600);

    act(() => void jest.advanceTimersByTime(30_000));

    expect(result.current.remainingSeconds).toBe(570);
    expect(fetchSpy).not.toHaveBeenCalled();
    expect(confirm).not.toHaveBeenCalled();
  });

  it("useSessionClock_should_ReAnchor_When_AnchorKeyChangesWithSameSeconds", () => {
    const { result, rerender } = setup(600);
    act(() => void jest.advanceTimersByTime(60_000));

    rerender({ seconds: 600, key: 2 });

    expect(result.current.remainingSeconds).toBe(600);
  });

  it("useSessionClock_should_ReportUndefined_When_NoExpiry", () => {
    const { result } = setup(undefined);

    expect(result.current.remainingSeconds).toBeUndefined();
    expect(result.current.warning).toBe("none");
  });

  it("useSessionClock_should_RetryConfirmAtFloorNotEveryTick_When_ConfirmKeepsFailing", async () => {
    const confirm = jest.fn().mockRejectedValue(new Error("offline"));
    setup(2, confirm);

    await act(async () => void jest.advanceTimersByTime(20_000));
    expect(confirm).toHaveBeenCalledTimes(1);

    await act(async () => void jest.advanceTimersByTime(15_000));
    expect(confirm).toHaveBeenCalledTimes(2);
  });
});
