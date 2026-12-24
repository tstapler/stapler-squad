import { act, renderHook } from "@testing-library/react";
import { DEFAULT_SORT_FIELD, useQueueFilters } from "../useQueueFilters";
import { Priority } from "@/gen/session/v1/types_pb";

const mockReplace = jest.fn();
let mockSearchParams = new URLSearchParams();

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ replace: mockReplace }),
  useSearchParams: () => mockSearchParams,
}));

const mount = (query = "") => {
  mockSearchParams = new URLSearchParams(query);
  return renderHook(() => useQueueFilters([]));
};
const lastUrl = () => new URLSearchParams(String(mockReplace.mock.calls.at(-1)?.[0]).slice(1));

beforeEach(() => mockReplace.mockClear());
afterEach(() => jest.useRealTimers());

describe("useQueueFilters", () => {
  it("seeds its state from the URL", () => {
    const { result } = mount(`priority=${Priority.HIGH}&severity=high&q=abc&dir=desc`);
    expect([...result.current.priorityFilter]).toEqual([Priority.HIGH]);
    expect([...result.current.severityFilter]).toEqual(["high"]);
    expect(result.current.searchText).toBe("abc");
    expect(result.current.sortDirection).toBe("desc");
    expect(result.current.activeFilterCount).toBe(3);
  });

  it("sorts by severity, not queue order, when the URL names no sort", () => {
    const { result } = mount();
    expect(result.current.sortField).toBe(DEFAULT_SORT_FIELD);
    expect(DEFAULT_SORT_FIELD).not.toBe("default");
    expect(result.current.activeFilterCount).toBe(0);
  });

  it("clearAllFilters empties every Set and removes the URL keys", () => {
    const query = ["priority=1", "priorityExclude=2", "reason=1", "reasonExclude=2", "severity=high", "severityExclude=low",
      "program=a", "programExclude=b", "category=c", "categoryExclude=d", "tag=e", "tagExclude=f", "pr=has-pr", "diverged=1", "q=x", "sort=name"].join("&");
    const { result } = mount(query);
    expect(result.current.activeFilterCount).toBe(16);
    act(() => result.current.clearAllFilters());
    const sets = (Object.values(result.current) as unknown[]).filter((v): v is Set<unknown> => v instanceof Set);
    expect(sets).toHaveLength(12);
    expect(sets.every((s) => s.size === 0)).toBe(true);
    expect(result.current.activeFilterCount).toBe(0);
    expect([...lastUrl().keys()]).toEqual([]);
  });

  it("cycles a severity through include, exclude and neutral", () => {
    const { result } = mount();
    const state = () => [[...result.current.severityFilter], [...result.current.severityExcludeFilter]];
    act(() => result.current.handleFilterBySeverity("high"));
    expect(state()).toEqual([["high"], []]);
    act(() => result.current.handleFilterBySeverity("high"));
    expect(state()).toEqual([[], ["high"]]);
    act(() => result.current.handleFilterBySeverity("high"));
    expect(state()).toEqual([[], []]);
  });

  it("updates search text at once but debounces the URL write", () => {
    jest.useFakeTimers();
    const { result } = mount();
    act(() => result.current.handleSearchTextChange("a"));
    act(() => result.current.handleSearchTextChange("ab"));
    expect(result.current.searchText).toBe("ab");
    act(() => { jest.advanceTimersByTime(299); });
    expect(mockReplace).not.toHaveBeenCalled();
    act(() => { jest.advanceTimersByTime(1); });
    expect(mockReplace).toHaveBeenCalledTimes(1);
    expect(lastUrl().get("q")).toBe("ab");
  });
});
