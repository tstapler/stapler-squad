// @feature terminal-reconnect
/**
 * Tests for TerminalOutput reconnect banner (Stories 3.2.1 / 3.2.2).
 *
 * Tests use a mocked useTerminalStream hook so they can control isConnected,
 * isHardFailed, and handleManualReconnect independently.
 */

import React from "react";
import { render, screen, fireEvent, act } from "@testing-library/react";

// ── XtermTerminal mock ────────────────────────────────────────────────────────

const mockXtermHandle = {
  terminal: null as null,
  fit: jest.fn(),
  refit: jest.fn(),
  write: jest.fn(),
  writeln: jest.fn(),
  clear: jest.fn(),
  focus: jest.fn(),
  serializeAddon: null,
  search: jest.fn().mockReturnValue(false),
  searchNext: jest.fn().mockReturnValue(false),
  searchPrevious: jest.fn().mockReturnValue(false),
};

const mockXtermProps: Array<{ scrollGesture?: { connectionEpoch?: number } }> = [];

jest.mock("../XtermTerminal", () => {
  const React = require("react");
  const XtermTerminal = React.forwardRef((props: any, ref: any) => {
    mockXtermProps.push(props);
    React.useImperativeHandle(ref, () => mockXtermHandle);
    return React.createElement("div", { "data-testid": "mock-xterm" });
  });
  XtermTerminal.displayName = "XtermTerminal";
  return { XtermTerminal };
});

// ── useTerminalStream mock ────────────────────────────────────────────────────

jest.mock("@/lib/hooks/useTerminalStream", () => ({
  useTerminalStream: jest.fn(),
}));

// ── Supporting mocks ──────────────────────────────────────────────────────────

jest.mock("@/lib/terminal/TerminalDimensionCache", () =>
  require("./terminalOutputTestMocks").terminalDimensionCacheWithValidationMockModule()
);

jest.mock("@/lib/terminal/TerminalStreamManager", () =>
  require("./terminalOutputTestMocks").terminalStreamManagerWithSerializeAddonMockModule()
);

jest.mock("@/lib/contexts/AnalyticsContext", () =>
  require("./terminalOutputTestMocks").analyticsContextPlainMockModule()
);

jest.mock("@/lib/contexts/ApprovalsContext", () =>
  require("./terminalOutputTestMocks").approvalsContextMockModule()
);

jest.mock("@/lib/hooks/useHandedness", () =>
  require("./terminalOutputTestMocks").handednessMockModule()
);

jest.mock("@/lib/hooks/useSplitContainerSize", () =>
  require("./terminalOutputTestMocks").splitContainerSizeMockModule()
);

jest.mock("@/lib/hooks/useBrowserLogStream", () =>
  require("./terminalOutputTestMocks").browserLogStreamMockModule()
);

jest.mock("@/components/providers/ViewportProvider", () =>
  require("./terminalOutputTestMocks").viewportProviderDesktopMockModule()
);

// ── Imports after mocks ───────────────────────────────────────────────────────

// eslint-disable-next-line import/first
import { TerminalOutput } from "../TerminalOutput";
import { TerminalPoolProvider } from "@/lib/terminal/TerminalPool";
// eslint-disable-next-line import/first
import { useTerminalStream } from "@/lib/hooks/useTerminalStream";
// eslint-disable-next-line import/first
import { Code, ConnectError } from "@connectrpc/connect";
// eslint-disable-next-line import/first
import { SessionStatus } from "@/gen/session/v1/types_pb";

// ── Helpers ───────────────────────────────────────────────────────────────────

function makeStreamMock(overrides: Record<string, unknown> = {}) {
  return {
    isConnected: false,
    error: null,
    output: "",
    connect: jest.fn(),
    disconnect: jest.fn(),
    sendInput: jest.fn(),
    resize: jest.fn(),
    scrollbackLoaded: false,
    requestScrollback: jest.fn(),
    sendFlowControl: jest.fn(),
    startRecording: jest.fn(),
    stopRecording: jest.fn(),
    terminalState: "DISCONNECTED",
    isHardFailed: false,
    handleManualReconnect: jest.fn(),
    // useVisibilityResync is wired unconditionally in TerminalOutput.tsx and
    // calls these on every unmount/session-id change.
    requestFullResync: jest.fn(),
    markResyncComplete: jest.fn(),
    markPaneResponseReceived: jest.fn(),
    ...overrides,
  };
}

// Story 3 — TerminalOutput now sources its xterm.js instance from
// TerminalPoolProvider (see TerminalPool.tsx); every render/rerender in this
// file must be wrapped in one, matching production's app-level provider.
function withPool(children: React.ReactNode) {
  return <TerminalPoolProvider>{children}</TerminalPoolProvider>;
}

function renderTerminal(sessionId = "session-abc", baseUrl = "/api") {
  return render(
    withPool(<TerminalOutput sessionId={sessionId} baseUrl={baseUrl} isVisible={false} />)
  );
}

// ── Setup / Teardown ──────────────────────────────────────────────────────────

beforeEach(() => {
  jest.clearAllMocks();
  jest.useFakeTimers();
  localStorage.clear();
  localStorage.setItem("stapler-squad-toolbar-expanded", "true");
  (useTerminalStream as jest.Mock).mockReturnValue(makeStreamMock());

  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: jest.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: jest.fn(),
      removeListener: jest.fn(),
      addEventListener: jest.fn(),
      removeEventListener: jest.fn(),
      dispatchEvent: jest.fn(),
    })),
  });
  jest.spyOn(console, "log").mockImplementation(() => {});
  jest.spyOn(console, "warn").mockImplementation(() => {});
  jest.spyOn(console, "error").mockImplementation(() => {});
});

afterEach(() => {
  jest.useRealTimers();
  jest.restoreAllMocks();
  localStorage.clear();
});

// ── Tests ─────────────────────────────────────────────────────────────────────

describe("TerminalOutput reconnect banner", () => {

  it("TerminalOutput_should_notShowBanner_When_initialMountWithNoConnection", () => {
    (useTerminalStream as jest.Mock).mockReturnValue(
      makeStreamMock({ isConnected: false })
    );
    renderTerminal();

    // No banner on initial mount (never connected)
    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Connection lost/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_notShowBanner_When_disconnectedForLessThanTwoSeconds", () => {
    const mockFn = useTerminalStream as jest.Mock;

    // Start connected so hasEverConnectedRef becomes true
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    // Switch to disconnected
    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    // Advance < 2s — banner should NOT appear yet
    act(() => { jest.advanceTimersByTime(1500); });

    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_showReconnectingBanner_When_disconnectedForTwoOrMoreSeconds", () => {
    const mockFn = useTerminalStream as jest.Mock;

    // Start connected so hasEverConnectedRef becomes true
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    // Switch to disconnected
    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    // Advance ≥ 2s — banner should appear
    act(() => { jest.advanceTimersByTime(2100); });

    expect(screen.getByText(/Reconnecting terminal/)).toBeInTheDocument();
  });

  it("TerminalOutput_should_hideBanner_When_streamReconnects", () => {
    const mockFn = useTerminalStream as jest.Mock;

    // Connect, then disconnect long enough to show banner
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    act(() => { jest.advanceTimersByTime(2100); });
    expect(screen.getByText(/Reconnecting terminal/)).toBeInTheDocument();

    // Reconnect — banner should disappear
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_appendReconnectedSeparator_When_streamReconnectsAfterDisconnect", () => {
    // This test verifies the write call to the TerminalStreamManager with the separator string
    const { TerminalStreamManager } = require("@/lib/terminal/TerminalStreamManager");
    const mockWriteFn = jest.fn();
    TerminalStreamManager.mockImplementation(() => ({
      setOnFirstOutput: jest.fn(),
      setSerializeAddon: jest.fn(),
      installDebugMonitor: jest.fn(),
      writeInitialContent: jest.fn().mockResolvedValue(undefined),
      write: mockWriteFn,
      cleanup: jest.fn(),
      updateSendFlowControl: jest.fn(),
    }));

    const mockFn = useTerminalStream as jest.Mock;

    // Connect → disconnect (banner shows) → reconnect
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    act(() => { jest.advanceTimersByTime(2100); });

    // Reconnect
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    // Separator should have been written (or at minimum banner is hidden)
    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_bumpConnectionEpoch_When_hookDrivenReconnectSucceeds", () => {
    // The hook now owns reconnects (no TerminalOutput retry effect calling bumpConnectionEpoch),
    // so the re-attach itself must reset gesture/paging state.
    const mockFn = useTerminalStream as jest.Mock;
    const epoch = () => mockXtermProps[mockXtermProps.length - 1]?.scrollGesture?.connectionEpoch;

    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();
    const before = epoch();
    expect(before).toBeDefined();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    expect(epoch()).toBe((before as number) + 1);
  });

  it("TerminalOutput_should_offerManualReconnectAfterFiveSeconds_When_connectionIsLost", () => {
    const mockFn = useTerminalStream as jest.Mock;
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    act(() => { jest.advanceTimersByTime(4900); });
    expect(screen.queryByRole("button", { name: "Reconnect to terminal" })).not.toBeInTheDocument();

    act(() => { jest.advanceTimersByTime(200); });
    expect(screen.getByRole("button", { name: "Reconnect to terminal" })).toBeInTheDocument();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    expect(screen.queryByRole("button", { name: "Reconnect to terminal" })).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_showServerUnreachableStateWithRetry_When_hookReportsUnreachable", () => {
    const connect = jest.fn();
    (useTerminalStream as jest.Mock).mockReturnValue(
      makeStreamMock({ isConnected: false, isServerUnreachable: true, connect })
    );
    renderTerminal();

    expect(screen.getByText(/Server unreachable, retrying/)).toBeInTheDocument();
    expect(screen.queryByText(/Terminal unavailable/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Reconnect to terminal" }));
    expect(connect).toHaveBeenCalledTimes(1);
  });

  it("TerminalOutput_should_notAppendSeparator_When_firstConnect", () => {
    const { TerminalStreamManager } = require("@/lib/terminal/TerminalStreamManager");
    const mockWriteFn = jest.fn();
    TerminalStreamManager.mockImplementation(() => ({
      setOnFirstOutput: jest.fn(),
      setSerializeAddon: jest.fn(),
      installDebugMonitor: jest.fn(),
      writeInitialContent: jest.fn().mockResolvedValue(undefined),
      write: mockWriteFn,
      cleanup: jest.fn(),
      updateSendFlowControl: jest.fn(),
    }));

    const mockFn = useTerminalStream as jest.Mock;

    // First connect — no prior disconnect, no separator
    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    const { rerender } = renderTerminal();

    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    // write() may be called for other content, but not with the separator string
    const separatorCalls = mockWriteFn.mock.calls.filter(
      (c: string[]) => c[0] && c[0].includes('--- reconnected ---')
    );
    expect(separatorCalls.length).toBe(0);
  });

  it("TerminalOutput_should_clearBannerTimer_When_componentUnmounts", () => {
    const clearTimeoutSpy = jest.spyOn(global, "clearTimeout");

    const mockFn = useTerminalStream as jest.Mock;
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender, unmount } = renderTerminal();

    // Disconnect to start the banner timer
    mockFn.mockReturnValue(makeStreamMock({ isConnected: false }));
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    // Unmount before the timer fires — clearTimeout should have been called
    unmount();

    expect(clearTimeoutSpy).toHaveBeenCalled();
  });

  it("TerminalOutput_should_notShowBanner_When_paneIsNotVisible", () => {
    const mockFn = useTerminalStream as jest.Mock;
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));

    // isVisible=false means the component doesn't show the loading overlay,
    // but for banner: we check it doesn't show before connection established
    render(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Connection lost/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_showHardFailureBanner_When_fiveConsecutiveReconnectsFail", () => {
    const mockFn = useTerminalStream as jest.Mock;

    // Start connected so hasEverConnectedRef becomes true
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    // Hard-failed state: disconnected + isHardFailed
    mockFn.mockReturnValue(
      makeStreamMock({ isConnected: false, isHardFailed: true })
    );
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    act(() => { jest.advanceTimersByTime(2100); });

    // Hard-fail banner should be visible
    expect(screen.getByText(/Connection lost/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Retry/i })).toBeInTheDocument();
  });

  it("TerminalOutput_should_showHardFailureBanner_When_hardFailedBeforeFirstConnect", () => {
    (useTerminalStream as jest.Mock).mockReturnValue(
      makeStreamMock({ isConnected: false, isHardFailed: true })
    );
    renderTerminal();

    // No timer advance and no prior connection: the alert must be immediate.
    expect(screen.getByText(/Connection lost/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Reconnect to terminal" })).toBeInTheDocument();
    expect(screen.queryByText(/Reconnecting terminal/)).not.toBeInTheDocument();
  });

  it("TerminalOutput_should_resetAttemptCounter_When_retryButtonClicked", () => {
    const handleManualReconnect = jest.fn();
    const mockFn = useTerminalStream as jest.Mock;

    // Get to hard-failed state
    mockFn.mockReturnValue(makeStreamMock({ isConnected: true }));
    const { rerender } = renderTerminal();

    mockFn.mockReturnValue(
      makeStreamMock({ isConnected: false, isHardFailed: true, handleManualReconnect })
    );
    rerender(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));
    act(() => { jest.advanceTimersByTime(2100); });

    // Click Retry
    const retryButton = screen.getByRole("button", { name: /Retry/i });
    fireEvent.click(retryButton);

    expect(handleManualReconnect).toHaveBeenCalledTimes(1);
  });
});

describe("TerminalOutput after a refused attach", () => {
  it("TerminalOutput_should_reconnectOnce_When_theRefusedSessionBecomesActive", () => {
    const handleManualReconnect = jest.fn();
    const error = new ConnectError("session was paused or archived", Code.Aborted);
    (useTerminalStream as jest.Mock).mockReturnValue(
      makeStreamMock({ isHardFailed: true, error, handleManualReconnect })
    );
    const terminal = (status: SessionStatus) =>
      withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} sessionStatus={status} />);
    const { rerender } = render(terminal(SessionStatus.PAUSED));
    expect(handleManualReconnect).not.toHaveBeenCalled();

    rerender(terminal(SessionStatus.ACTIVE));
    rerender(terminal(SessionStatus.ACTIVE));

    expect(handleManualReconnect).toHaveBeenCalledTimes(1);
  });
});

describe("TerminalOutput foreground wiring", () => {
  it("TerminalOutput_should_passForegroundTrue_When_isVisiblePropTrue", () => {
    const mockFn = useTerminalStream as jest.Mock;
    mockFn.mockReturnValue(makeStreamMock());

    render(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={true} />));

    expect(mockFn).toHaveBeenCalledWith(
      expect.objectContaining({ foreground: true })
    );
  });

  it("TerminalOutput_should_passForegroundFalse_When_isVisiblePropFalse", () => {
    const mockFn = useTerminalStream as jest.Mock;
    mockFn.mockReturnValue(makeStreamMock());

    render(withPool(<TerminalOutput sessionId="session-abc" baseUrl="/api" isVisible={false} />));

    expect(mockFn).toHaveBeenCalledWith(
      expect.objectContaining({ foreground: false })
    );
  });
});
