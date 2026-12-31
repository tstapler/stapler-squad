import React, { forwardRef, useImperativeHandle } from "react";
import { act, render, screen, fireEvent } from "@testing-library/react";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import type { LogViewerTimeRange } from "@/lib/hooks/useLogViewer";
import LogsPage from "./page";

let range: LogViewerTimeRange | undefined;
const refresh = jest.fn();
const openShortcutHelp = jest.fn();

jest.mock("@/components/shared/LogViewer", () => ({
  LogViewer: forwardRef(function LogViewerStub({ timeRange }: { timeRange?: LogViewerTimeRange }, ref) {
    range = timeRange;
    useImperativeHandle(ref, () => ({ refresh, openShortcutHelp }), []);
    return null;
  }),
}));
jest.mock("@/lib/analytics/usePageView", () => ({ usePageView: () => {} }));
jest.mock("@/lib/analytics", () => ({ useAnalytics: () => ({ track: jest.fn() }) }));

const NOW = Date.parse("2026-01-01T12:00:00.000Z");
const HOUR = 60 * 60 * 1000;

function choose(option: string) {
  fireEvent.click(screen.getByRole("button", { name: /^Time range:/ }));
  fireEvent.click(screen.getByRole("option", { name: option }));
}

function chooseCustom() {
  fireEvent.click(screen.getByRole("button", { name: /^Time range:/ }));
  fireEvent.click(screen.getByRole("button", { name: "Custom range..." }));
  fireEvent.change(screen.getByLabelText("Start date and time"), { target: { value: "2025-12-01T10:00" } });
  fireEvent.change(screen.getByLabelText("End date and time"), { target: { value: "2025-12-01T11:00" } });
  fireEvent.click(screen.getByRole("button", { name: "Apply" }));
}

describe("logs page time range", () => {
  beforeEach(() => {
    jest.useFakeTimers({ now: NOW });
    refresh.mockClear();
  });
  afterEach(() => jest.useRealTimers());

  it("leaves a relative window open-ended so live tail follows it", () => {
    render(<LogsPage />);
    expect(range).toEqual({ start: new Date(NOW - HOUR), end: undefined });

    choose("Last 4 hours");
    expect(range).toEqual({ start: new Date(NOW - 4 * HOUR), end: undefined });
  });

  it("bounds a custom range and drops the bound for all time", () => {
    render(<LogsPage />);
    chooseCustom();
    expect(range).toEqual({ start: new Date("2025-12-01T10:00"), end: new Date("2025-12-01T11:00") });

    choose("All time");
    expect(range).toBeUndefined();
  });

  it.each([
    ["button", () => fireEvent.click(screen.getByRole("button", { name: "Refresh logs" }))],
    ["r key", () => fireEvent.keyDown(document.body, { key: "r" })],
  ])("moves a relative window up to now on refresh (%s)", (_, trigger) => {
    render(<LogsPage />);
    jest.setSystemTime(NOW + 2 * HOUR);
    trigger();

    expect(range).toEqual({ start: new Date(NOW + HOUR), end: undefined });
  });

  it("re-fetches a custom range as it is on refresh", () => {
    render(<LogsPage />);
    chooseCustom();
    jest.setSystemTime(NOW + 2 * HOUR);
    fireEvent.click(screen.getByRole("button", { name: "Refresh logs" }));

    expect(refresh).toHaveBeenCalledTimes(1);
    expect(range?.end).toEqual(new Date("2025-12-01T11:00"));
  });
});

describe("logs page shortcut help button", () => {
  afterEach(() => act(() => setSingleCharEnabled(true)));

  it("opens the help, and stops advertising ? while single-character shortcuts are off", () => {
    render(<LogsPage />);
    const button = screen.getByRole("button", { name: /All shortcuts/ });
    expect(button).toHaveTextContent("? All shortcuts");

    act(() => setSingleCharEnabled(false));
    expect(button).not.toHaveTextContent("?");
    fireEvent.click(button);
    expect(openShortcutHelp).toHaveBeenCalledTimes(1);
  });
});
