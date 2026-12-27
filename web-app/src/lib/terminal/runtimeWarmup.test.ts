import { resetRuntimeWarmupForTest, warmReviewQueueRuntime } from "./runtimeWarmup";

const mockDetail = jest.fn();
const mockTerminal = jest.fn();
jest.mock("@/components/sessions/SessionDetailView", () => { mockDetail(); return { SessionDetailView: () => null }; });
jest.mock("@/components/sessions/TerminalOutput", () => { mockTerminal(); return { TerminalOutput: () => null }; });

const microtasks = () => new Promise((r) => jest.requireActual("timers").setImmediate(r));

describe("warmReviewQueueRuntime", () => {
  beforeEach(() => {
    resetRuntimeWarmupForTest();
    mockDetail.mockClear();
    mockTerminal.mockClear();
    jest.useFakeTimers();
  });
  afterEach(() => jest.useRealTimers());

  it("warmup_should_ScheduleOnce_When_CalledRepeatedly", () => {
    const idle = jest.fn(() => 1);
    Object.defineProperty(window, "requestIdleCallback", { value: idle, configurable: true });
    warmReviewQueueRuntime();
    warmReviewQueueRuntime();
    expect(idle).toHaveBeenCalledTimes(1);
    expect(mockDetail).not.toHaveBeenCalled();
  });

  it("warmup_should_ImportBothChunks_When_TheBrowserIsIdle", async () => {
    Object.defineProperty(window, "requestIdleCallback", { value: (cb: () => void) => { cb(); return 1; }, configurable: true });
    warmReviewQueueRuntime();
    await microtasks();
    expect(mockDetail).toHaveBeenCalledTimes(1);
    expect(mockTerminal).toHaveBeenCalledTimes(1);
  });

  it("warmup_should_FallBackToATimeout_When_NoIdleCallback", () => {
    Object.defineProperty(window, "requestIdleCallback", { value: undefined, configurable: true });
    const spy = jest.spyOn(globalThis, "setTimeout");
    warmReviewQueueRuntime();
    expect(spy).toHaveBeenCalledWith(expect.any(Function), 0);
    spy.mockRestore();
  });
});
