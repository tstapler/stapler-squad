import { act, renderHook } from "@testing-library/react";
import { getSingleCharEnabled, setSingleCharEnabled, SINGLE_CHAR_STORAGE_KEY, useSingleCharEnabled } from "../singleCharConfig";

beforeEach(() => localStorage.clear());

describe("singleCharConfig", () => {
  it("defaults to on and persists the choice in localStorage", () => {
    expect(getSingleCharEnabled()).toBe(true);
    setSingleCharEnabled(false);
    expect(localStorage.getItem(SINGLE_CHAR_STORAGE_KEY)).toBe("false");
    expect(getSingleCharEnabled()).toBe(false);
    setSingleCharEnabled(true);
    expect(getSingleCharEnabled()).toBe(true);
  });

  it("re-renders subscribers on change, including a change made in another tab", () => {
    const { result } = renderHook(() => useSingleCharEnabled());
    expect(result.current).toBe(true);
    act(() => setSingleCharEnabled(false));
    expect(result.current).toBe(false);
    act(() => {
      localStorage.setItem(SINGLE_CHAR_STORAGE_KEY, "true");
      window.dispatchEvent(new StorageEvent("storage", { key: SINGLE_CHAR_STORAGE_KEY }));
    });
    expect(result.current).toBe(true);
  });
});
