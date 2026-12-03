import { renderHook, waitFor } from "@testing-library/react";
import { useUnfinishedWork } from "@/lib/hooks/useUnfinishedWork";

const mockWatch = jest.fn();
jest.mock("@connectrpc/connect", () => ({
  createClient: jest.fn(() => ({ watchUnfinishedWork: mockWatch })),
}));
jest.mock("@/lib/api/transport", () => ({ getWatchTransport: () => ({}) }));

const pending = () => new Promise<never>(() => {});

describe("useUnfinishedWork", () => {
  it("reports no completed scan until the stream delivers scanCompleted", () => {
    mockWatch.mockImplementation(async function* () {
      await pending();
    });
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    expect(result.current.hasScanned).toBe(false);
    expect(result.current.watchError).toBeNull();
    unmount();
  });

  it("counts a scanCompleted without a timestamp as a completed scan", async () => {
    mockWatch.mockImplementation(async function* () {
      yield { payload: { case: "scanCompleted", value: {} } };
      await pending();
    });
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await waitFor(() => expect(result.current.hasScanned).toBe(true));
    expect(result.current.lastScanTime).toBeNull();
    unmount();
  });

  it.each([
    ["the watch fails", async function* () { throw new Error("watch down"); }, "watch down"],
    ["the watch ends before any scan", async function* () {}, "the connection closed"],
  ])("reports an error when %s", async (_name, stream, message) => {
    mockWatch.mockImplementation(stream);
    const { result, unmount } = renderHook(() => useUnfinishedWork());
    await waitFor(() => expect(result.current.watchError).toBe(message));
    expect(result.current.hasScanned).toBe(false);
    unmount();
  });
});
