import { resetRuntimeWarmupForTest, warmReviewQueueRuntime } from "./runtimeWarmup";

jest.mock("@/components/sessions/SessionDetailView", () => ({ SessionDetailView: () => null }));
jest.mock("@/components/sessions/TerminalOutput", () => ({ TerminalOutput: () => null }));

describe("warmReviewQueueRuntime", () => {
  beforeEach(() => {
    resetRuntimeWarmupForTest();
    jest.useFakeTimers();
  });
  afterEach(() => jest.useRealTimers());

  it("warmup_should_ScheduleOnce_When_CalledRepeatedly", () => {
    const idle = jest.fn((cb: () => void) => { cb(); return 1; });
    Object.defineProperty(window, "requestIdleCallback", { value: idle, configurable: true });
    warmReviewQueueRuntime();
    warmReviewQueueRuntime();
    expect(idle).toHaveBeenCalledTimes(1);
  });

  it("warmup_should_FallBackToATimeout_When_NoIdleCallback", () => {
    Object.defineProperty(window, "requestIdleCallback", { value: undefined, configurable: true });
    const spy = jest.spyOn(globalThis, "setTimeout");
    warmReviewQueueRuntime();
    expect(spy).toHaveBeenCalledWith(expect.any(Function), 0);
    jest.runOnlyPendingTimers();
    spy.mockRestore();
  });
});
