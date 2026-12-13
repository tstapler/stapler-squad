import { act, renderHook } from "@testing-library/react";
import { useUnfinishedWork } from "@/lib/hooks/useUnfinishedWork";

const mockWatch = jest.fn();
jest.mock("@connectrpc/connect", () => ({
  createClient: jest.fn(() => ({ watchUnfinishedWork: mockWatch })),
}));
jest.mock("@/lib/api/transport", () => ({ getWatchTransport: () => ({}) }));

const pending = () => new Promise<never>(() => {});
const completed = (failedRepos: string[] = []) => ({ payload: { case: "scanCompleted", value: { failedRepos } } });
const silent = async function* () {
  await pending();
};

const advance = (ms: number) => act(() => jest.advanceTimersByTimeAsync(ms));

describe("useUnfinishedWork", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    mockWatch.mockReset();
  });
  afterEach(() => jest.useRealTimers());

  it("reports no completed scan until the stream delivers scanCompleted", async () => {
    mockWatch.mockImplementation(silent);
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await advance(0);
    expect(result.current.hasScanned).toBe(false);
    expect(result.current.watchError).toBeNull();
    unmount();
  });

  it("counts a scanCompleted without a timestamp, and keeps the repos it could not list", async () => {
    mockWatch.mockImplementation(async function* () {
      yield completed(["/r/broken"]);
      await pending();
    });
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await advance(0);
    expect(result.current.hasScanned).toBe(true);
    expect(result.current.failedRepos).toEqual(["/r/broken"]);
    expect(result.current.lastScanTime).toBeNull();
    unmount();
  });

  it.each([
    ["fails", async function* () { throw new Error("watch down"); }, "watch down"],
    ["ends cleanly", async function* () {}, "the connection closed"],
  ])("reports an error and reconnects when the watch %s, clearing the error on reconnect", async (_name, stream, message) => {
    mockWatch.mockImplementationOnce(stream).mockImplementation(silent);
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await advance(0);
    expect(result.current.watchError).toBe(message);

    await advance(3000);
    expect(mockWatch).toHaveBeenCalledTimes(2);
    expect(result.current.watchError).toBeNull();
    unmount();
  });

  it("waits for the new connection to confirm before an empty list counts as scanned", async () => {
    mockWatch
      .mockImplementationOnce(async function* () {
        yield completed();
      })
      .mockImplementation(silent);
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await advance(3000);
    expect(mockWatch).toHaveBeenCalledTimes(2);
    expect(result.current.hasScanned).toBe(false);
    unmount();
  });
});
