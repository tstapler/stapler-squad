import { act, render } from "@testing-library/react";
import { ViewportProvider } from "@/components/providers/ViewportProvider";
import { initialPaneState } from "@/lib/pane/paneUtils";
import { useWindowManager } from "../useWindowManager";
import * as windowPersistence from "../windowPersistence";
import type { NamedWindow } from "../windowTypes";

const LS_KEY = "cockpit.windowLayout";
const SAVE_DEBOUNCE_PAST_MS = 1000;

function Harness() {
  useWindowManager([{ id: "s1" }]);
  return null;
}

const setWidth = (w: number) => Object.defineProperty(window, "innerWidth", { configurable: true, value: w });
const resizeTo = (w: number) => { setWidth(w); act(() => { window.dispatchEvent(new Event("resize")); }); };

describe("saved window layout across viewport changes", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    localStorage.clear();
    Object.defineProperty(window, "matchMedia", {
      configurable: true,
      value: (query: string) => ({ matches: false, media: query, addEventListener: jest.fn(), removeEventListener: jest.fn() }),
    });
  });
  afterEach(() => {
    jest.useRealTimers();
    jest.restoreAllMocks();
  });

  it("never saves, bumps the revision, or rewrites the stored JSON when the viewport goes narrow and back", () => {
    const windows: NamedWindow[] = [{ id: "w1", name: "Window 1", paneState: initialPaneState() }];
    const stored = JSON.stringify({ version: 2, revision: 4, windows });
    localStorage.setItem(LS_KEY, stored);
    const saveSpy = jest.spyOn(windowPersistence, "saveWindowLayout");

    setWidth(1500);
    render(<ViewportProvider><Harness /></ViewportProvider>);
    act(() => { jest.advanceTimersByTime(SAVE_DEBOUNCE_PAST_MS); });

    for (const width of [1200, 950, 880, 700, 390, 700, 880, 950, 1200, 1500]) {
      resizeTo(width);
      act(() => { window.dispatchEvent(new Event("focus")); });
      act(() => { jest.advanceTimersByTime(SAVE_DEBOUNCE_PAST_MS); });
    }

    expect(saveSpy).not.toHaveBeenCalled();
    expect(localStorage.getItem(LS_KEY)).toBe(stored);
    expect(JSON.parse(localStorage.getItem(LS_KEY) ?? "{}").revision).toBe(4);
  });
});
