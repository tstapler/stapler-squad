import { fireEvent, renderHook } from "@testing-library/react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { setSingleCharEnabled } from "@/lib/shortcuts/singleCharConfig";
import { useReviewQueueNavigation } from "../useReviewQueueNavigation";

const items = [{ sessionId: "a" }, { sessionId: "b" }, { sessionId: "c" }] as ReviewItem[];

beforeEach(() => localStorage.clear());

describe("useReviewQueueNavigation single-character shortcuts", () => {
  it("] and [ navigate while the setting is on", () => {
    const onNavigate = jest.fn();
    renderHook(() => useReviewQueueNavigation({ items, onNavigate }));
    fireEvent.keyDown(document.body, { key: "]" });
    fireEvent.keyDown(document.body, { key: "[" });
    expect(onNavigate.mock.calls.map((c) => c[1])).toEqual([1, 0]);
  });

  it("] and [ do nothing while the setting is off, without a remount", () => {
    const onNavigate = jest.fn();
    renderHook(() => useReviewQueueNavigation({ items, onNavigate }));
    setSingleCharEnabled(false);
    // fireEvent returns false when the handler called preventDefault
    expect(fireEvent.keyDown(document.body, { key: "]" })).toBe(true);
    expect(fireEvent.keyDown(document.body, { key: "[" })).toBe(true);
    expect(onNavigate).not.toHaveBeenCalled();
  });
});
