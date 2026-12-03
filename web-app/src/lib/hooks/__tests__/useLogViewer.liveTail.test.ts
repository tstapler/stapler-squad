/**
 * useLogViewer driven by the real useLiveTail against an in-memory GetLogs that
 * filters and pages like the server (newest-first, inclusive start/end).
 */

import { renderHook, act } from "@testing-library/react";
import { timestampFromDate, timestampDate } from "@bufbuild/protobuf/wkt";
import type { Timestamp } from "@bufbuild/protobuf/wkt";
import { useLogViewer, type LogViewerOptions } from "../useLogViewer";

interface Line {
  message: string;
  level: string;
  timestamp: Timestamp;
}
interface Request {
  limit: number;
  offset: number;
  levels?: string[];
  startTime?: Timestamp;
  endTime?: Timestamp;
}

const T0 = Date.parse("2026-01-01T00:00:00.000Z");
let file: Line[] = [];
let gate: Promise<void> | null = null;

function line(message: string, atMs: number, level = "INFO"): Line {
  return { message, level, timestamp: timestampFromDate(new Date(T0 + atMs)) };
}

function answer(req: Request) {
  const matches = file
    .filter((l) => !req.startTime || timestampDate(l.timestamp) >= timestampDate(req.startTime))
    .filter((l) => !req.endTime || timestampDate(l.timestamp) <= timestampDate(req.endTime))
    .filter((l) => !req.levels || req.levels.includes(l.level))
    .reverse();
  return {
    entries: matches.slice(req.offset, req.offset + req.limit),
    totalCount: matches.length,
    hasMore: req.offset + req.limit < matches.length,
  };
}

const mockGetLogs = jest.fn(async (req: Request) => {
  const response = answer(req);
  if (gate) await gate;
  return response;
});

jest.mock("@connectrpc/connect", () => ({ createClient: jest.fn(() => ({ getLogs: mockGetLogs })) }));
jest.mock("@connectrpc/connect-web", () => ({ createConnectTransport: jest.fn(() => ({})) }));
jest.mock("@/lib/config", () => ({
  getApiBaseUrl: jest.fn(() => "http://localhost:8543"),
  createAuthInterceptor: jest.fn(() => jest.fn()),
}));

const tick = (ms = 12_000) => act(() => jest.advanceTimersByTimeAsync(ms));
const messages = (r: { current: { logs: { message: string }[] } }) => r.current.logs.map((l) => l.message);

function open(options?: LogViewerOptions) {
  return renderHook((o?: LogViewerOptions) => useLogViewer("app", undefined, o), { initialProps: options });
}

describe("useLogViewer live tail", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    mockGetLogs.mockClear();
    gate = null;
    file = [line("one", 0), line("two", 1000)];
  });
  afterEach(() => jest.useRealTimers());

  it("shows each line once when the first poll is due before the initial fetch answers", async () => {
    let release = () => {};
    gate = new Promise<void>((resolve) => (release = resolve));
    const { result } = open();
    await tick(100);
    gate = null;
    await act(async () => release());
    await tick();

    expect(messages(result)).toEqual(["one", "two"]);
  });

  it("appends matching lines while a level filter is active", async () => {
    const { result } = open();
    await tick();
    act(() => result.current.setLevelFilters(["ERROR"]));
    file.push(line("boom", 5000, "ERROR"));
    await tick();

    expect(messages(result)).toEqual(["boom"]);
    act(() => result.current.setLevelFilters([]));
    expect(messages(result)).toEqual(["one", "two", "boom"]);
  });

  it("keeps following after the log file rotates", async () => {
    const { result } = open();
    await tick();
    file = [line("after rotation", 60_000)];
    await tick();

    expect(messages(result)).toEqual(["one", "two", "after rotation"]);
  });

  it("appends a line stamped slightly before the newest one seen, once", async () => {
    const { result } = open();
    await tick();
    file.push(line("late writer", 999));
    await tick();
    await tick();

    expect(messages(result)).toEqual(["one", "two", "late writer"]);
  });

  it("discards a poll answered after the time range changed", async () => {
    const { result, rerender } = open();
    await tick();
    file.push(line("stale", 2000));
    let release = () => {};
    gate = new Promise<void>((resolve) => (release = resolve));
    await tick();
    gate = null;
    rerender({ timeRange: { start: new Date(T0), end: new Date(T0 + 500) } });
    await tick(100);
    await act(async () => release());
    await tick();

    expect(messages(result)).toEqual(["one"]);
  });

  it("keeps every line of a burst larger than one page", async () => {
    const { result } = open();
    await tick();
    for (let i = 0; i < 450; i++) file.push(line(`burst ${i}`, 2000 + i));
    await tick();

    expect(result.current.logs).toHaveLength(452);
  });

  it("keeps every line of a burst whose last write carries an early timestamp", async () => {
    const { result } = open();
    await tick();
    for (let i = 0; i < 450; i++) file.push(line(`burst ${i}`, 2000 + i));
    file.push(line("late writer", 2100));
    await tick();
    await tick();

    expect(result.current.logs).toHaveLength(453);
  });

  it("bounds the lines held in the browser, dropping the oldest", async () => {
    const { result } = open();
    await tick();
    for (let i = 0; i < 1500; i++) file.push(line(`a ${i}`, 2000 + i));
    await tick();
    for (let i = 0; i < 1500; i++) file.push(line(`b ${i}`, 10_000 + i));
    await tick();

    expect(result.current.logs).toHaveLength(2000);
    expect(result.current.logs.at(-1)?.message).toBe("b 1499");
  });

  it("counts only the queued lines that pass the current filters", async () => {
    const { result } = open();
    await tick();
    act(() => result.current.onAtBottomStateChange(false));
    file.push(line("quiet", 5000), line("boom", 5001, "ERROR"), line("also quiet", 5002));
    await tick();
    expect(result.current.queuedNewLineCount).toBe(3);

    act(() => result.current.setLevelFilters(["ERROR"]));
    expect(result.current.queuedNewLineCount).toBe(1);
    act(() => {
      result.current.setLevelFilters([]);
      result.current.setSearchQuery("quiet");
    });
    expect(result.current.queuedNewLineCount).toBe(2);
    act(() => result.current.onAtBottomStateChange(true));
    expect(result.current.queuedNewLineCount).toBe(0);
  });

  it("never trims a paused reader's view, and catches up once they resume", async () => {
    const { result } = open();
    await tick();
    act(() => result.current.onAtBottomStateChange(false));
    for (let batch = 0; batch < 6; batch++) {
      for (let i = 0; i < 1900; i++) file.push(line(`b${batch} ${i}`, 10_000 * (batch + 1) + i));
      await tick();
    }

    expect(result.current.logs[0].message).toBe("one");
    expect(result.current.logs).toHaveLength(2 + 5 * 1900);
    expect(result.current.queuedNewLineCount).toBe(6 * 1900);

    act(() => result.current.onAtBottomStateChange(true));
    await tick();
    expect(result.current.logs).toHaveLength(2000);
    expect(result.current.logs.at(-1)?.message).toBe("b5 1899");
  });

  it("never leaves a hole when one poll finds more lines than it can fetch", async () => {
    const { result } = open();
    await tick();
    act(() => result.current.onAtBottomStateChange(false));
    for (let i = 0; i < 2500; i++) file.push(line(`n ${i}`, 10_000 + i));
    await tick();

    expect(messages(result)).toEqual(["one", "two"]);
    expect(result.current.queuedNewLineCount).toBe(2000);

    act(() => result.current.onAtBottomStateChange(true));
    await tick();
    expect(result.current.logs).toHaveLength(2000);
    expect(result.current.logs[0].message).toBe("n 500");
    expect(result.current.serverTotalCount).toBe(2502);
  });

  it("asks only for lines since the newest one held", async () => {
    open();
    await tick();
    for (let i = 0; i < 50; i++) file.push(line(`n ${i}`, 60_000 + i));
    await tick();
    await tick();

    const start = mockGetLogs.mock.calls.at(-1)?.[0].startTime;
    expect(start && timestampDate(start).getTime()).toBeGreaterThan(T0 + 50_000);
  });
});
