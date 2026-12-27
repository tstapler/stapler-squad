/**
 * Focused tests for LogViewer's new contracts (this PR adds both): the
 * onStateChange callback that lifts logs/rawEntries/error up to a page-level
 * toolbar, and the forwardRef-exposed refresh() handle. Child rendering
 * (VirtualLogList, LogViewerToolbar, etc.) is stubbed out — those have their
 * own tests — so this only exercises the wiring LogViewer itself owns.
 */

import { createRef } from "react";
import { act, render, waitFor, fireEvent } from "@testing-library/react";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { LogViewer, type LogViewerHandle } from "./LogViewer";

const mockGetLogs = jest.fn();

jest.mock("@connectrpc/connect", () => ({
  createClient: jest.fn(() => ({ getLogs: mockGetLogs })),
}));

jest.mock("@connectrpc/connect-web", () => ({
  createConnectTransport: jest.fn(() => ({})),
}));

jest.mock("@/lib/config", () => ({
  getApiBaseUrl: jest.fn(() => "http://localhost:8543"),
  createAuthInterceptor: jest.fn(() => jest.fn()),
}));

// Live-tail defaults to enabled and fetches immediately on mount — not what
// these tests are about, so it's neutralized the same way useLogViewer's own
// tests do (mock its module rather than letting it race the assertions below).
jest.mock("@/lib/hooks/useLiveTail", () => ({
  useLiveTail: () => [{ isActive: true, isPaused: false, newLogCount: 0, lastFetch: null, error: null }, {}],
}));

let selectedRow: number | null = null;
jest.mock("./VirtualLogList", () => ({
  VirtualLogList: ({ selectedRowIndex }: { selectedRowIndex: number | null }) => {
    selectedRow = selectedRowIndex;
    return <div data-testid="virtual-log-list-stub" />;
  },
}));
jest.mock("./JumpToLatestButton", () => ({
  JumpToLatestButton: () => null,
}));
jest.mock("./ShortcutHelpOverlay", () => ({
  ShortcutHelpOverlay: ({ isOpen }: { isOpen?: boolean }) => (isOpen ? <div data-testid="help-open" /> : null),
}));

function protoEntry(message: string) {
  return { message, level: "INFO", timestamp: undefined };
}

describe("LogViewer", () => {
  beforeEach(() => {
    mockGetLogs.mockReset();
    localStorage.clear();
  });

  it("? opens the shortcut help only while single-character shortcuts are on", () => {
    mockGetLogs.mockResolvedValue({ entries: [], totalCount: 0 });
    const view = render(<LogViewer source="app" />);
    act(() => setSingleCharEnabled(false));
    fireEvent.keyDown(document.body, { key: "?" });
    expect(view.queryByTestId("help-open")).toBeNull();
    act(() => setSingleCharEnabled(true));
    fireEvent.keyDown(document.body, { key: "?" });
    expect(view.queryByTestId("help-open")).not.toBeNull();
  });

  it("opens the shortcut help through the ref while single-character shortcuts are off", () => {
    mockGetLogs.mockResolvedValue({ entries: [], totalCount: 0 });
    const ref = createRef<LogViewerHandle>();
    const view = render(<LogViewer source="app" ref={ref} />);
    act(() => setSingleCharEnabled(false));
    act(() => ref.current?.openShortcutHelp());
    expect(view.queryByTestId("help-open")).not.toBeNull();
    act(() => setSingleCharEnabled(true));
  });

  it("gives the session tab a shortcut help button only while single-character shortcuts are off", () => {
    mockGetLogs.mockResolvedValue({ entries: [], totalCount: 0 });
    const view = render(<LogViewer source="session" sessionId="s1" />);
    expect(view.queryByRole("button", { name: "Shortcuts" })).toBeNull();
    act(() => setSingleCharEnabled(false));
    fireEvent.click(view.getByRole("button", { name: "Shortcuts" }));
    expect(view.queryByTestId("help-open")).not.toBeNull();
    act(() => setSingleCharEnabled(true));
  });

  it("reports logs, rawEntries, and error via onStateChange after a successful fetch", async () => {
    mockGetLogs.mockResolvedValueOnce({ entries: [protoEntry("hello")], totalCount: 1 });
    const onStateChange = jest.fn();

    render(<LogViewer source="app" onStateChange={onStateChange} />);

    await waitFor(() =>
      expect(onStateChange).toHaveBeenCalledWith(
        expect.objectContaining({
          logs: expect.arrayContaining([expect.objectContaining({ message: "hello" })]),
          rawEntries: expect.arrayContaining([expect.objectContaining({ message: "hello" })]),
          totalCount: 1,
          error: null,
        }),
      ),
    );
  });

  it("reports a non-null error via onStateChange when the fetch fails", async () => {
    mockGetLogs.mockRejectedValueOnce(new Error("backend unavailable"));
    const onStateChange = jest.fn();

    render(<LogViewer source="app" onStateChange={onStateChange} />);

    await waitFor(() =>
      expect(onStateChange).toHaveBeenCalledWith(expect.objectContaining({ error: "backend unavailable" })),
    );
  });

  it.each(["j", "k", "ArrowDown", "ArrowUp"])("selects the newest row on the first %s", async (key) => {
    mockGetLogs.mockResolvedValueOnce({ entries: [protoEntry("new"), protoEntry("mid"), protoEntry("old")], totalCount: 3 });
    const onStateChange = jest.fn();
    render(<LogViewer source="app" onStateChange={onStateChange} />);
    await waitFor(() => expect(onStateChange.mock.calls.at(-1)?.[0].logs).toHaveLength(3));

    fireEvent.keyDown(document.body, { key });

    expect(selectedRow).toBe(2);
  });

  it("re-fetches when the exposed ref's refresh() is called", async () => {
    mockGetLogs.mockResolvedValueOnce({ entries: [protoEntry("first")], totalCount: 1 });
    const ref = createRef<LogViewerHandle>();

    render(<LogViewer source="app" ref={ref} />);
    await waitFor(() => expect(mockGetLogs).toHaveBeenCalledTimes(1));

    mockGetLogs.mockResolvedValueOnce({ entries: [protoEntry("second")], totalCount: 1 });
    ref.current?.refresh();

    await waitFor(() => expect(mockGetLogs).toHaveBeenCalledTimes(2));
  });
});
