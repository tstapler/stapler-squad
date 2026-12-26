import { act, renderHook } from "@testing-library/react";
import { DEFAULT_SORT_FIELD, useQueueFilters } from "../useQueueFilters";
import { GroupingStrategy } from "@/lib/grouping/strategies";
import { Priority } from "@/gen/session/v1/types_pb";

const mockReplace = jest.fn();
let mockSearchParams = new URLSearchParams();

jest.mock("@/lib/nav", () => ({
  ...jest.requireActual("@/lib/nav/impl.memory"),
  useRouter: () => ({ replace: mockReplace }),
  useSearchParams: () => mockSearchParams,
}));

type Filters = ReturnType<typeof useQueueFilters>;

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

  it("seeds each include and exclude Set from its own URL key", () => {
    const { result } = mount("priority=1&priorityExclude=2&reason=1&reasonExclude=2&severity=high&severityExclude=low&program=a&programExclude=b&category=c&categoryExclude=d&tag=e&tagExclude=f");
    const r = result.current;
    expect([r.priorityFilter, r.priorityExcludeFilter, r.reasonFilter, r.reasonExcludeFilter, r.severityFilter, r.severityExcludeFilter,
      r.programFilter, r.programExcludeFilter, r.categoryFilter, r.categoryExcludeFilter, r.tagFilter, r.tagExcludeFilter].map((s) => [...s]))
      .toEqual([[1], [2], [1], [2], ["high"], ["low"], ["a"], ["b"], ["c"], ["d"], ["e"], ["f"]]);
  });

  it("still honours a bookmarked ?sort=default", () => {
    expect(mount("sort=default").result.current.sortField).toBe("default");
  });

  it("drops a pending search write on unmount", () => {
    jest.useFakeTimers();
    const { result, unmount } = mount();
    act(() => result.current.handleSearchTextChange("abc"));
    unmount();
    act(() => { jest.advanceTimersByTime(300); });
    expect(mockReplace).not.toHaveBeenCalled();
  });

  it("sorts by severity, not queue order, when the URL names no sort", () => {
    const { result } = mount();
    expect(result.current.sortField).toBe("severity");
    expect(DEFAULT_SORT_FIELD).toBe("severity");
    expect(result.current.activeFilterCount).toBe(0);
  });

  it("clearAllFilters empties every Set and removes the URL keys", () => {
    const query = ["priority=1", "priorityExclude=2", "reason=1", "reasonExclude=2", "severity=high", "severityExclude=low",
      "program=a", "programExclude=b", "category=c", "categoryExclude=d", "tag=e", "tagExclude=f", "pr=has-pr", "diverged=1", "q=x", "sort=name", "dir=desc", `group=${GroupingStrategy.Tag}`].join("&");
    const { result } = mount(query);
    expect(result.current.activeFilterCount).toBe(17);
    act(() => result.current.clearAllFilters());
    const sets = (Object.values(result.current) as unknown[]).filter((v): v is Set<unknown> => v instanceof Set);
    expect(sets).toHaveLength(12);
    expect(sets.every((s) => s.size === 0)).toBe(true);
    expect(result.current.activeFilterCount).toBe(0);
    expect(result.current.sortDirection).toBe("asc");
    expect(result.current.groupingStrategy).toBe(GroupingStrategy.None);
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

  it.each([
    ["sort", "name", (f: Filters) => f.handleSortFieldChange("name"), (f: Filters) => f.sortField],
    ["dir", "desc", (f: Filters) => f.handleSortDirectionChange("desc"), (f: Filters) => f.sortDirection],
    ["group", GroupingStrategy.Tag, (f: Filters) => f.handleGroupingStrategyChange(GroupingStrategy.Tag), (f: Filters) => f.groupingStrategy],
    ["pr", "has-pr", (f: Filters) => f.handlePrFilterChange("has-pr"), (f: Filters) => f.prFilter],
    ["diverged", "1", (f: Filters) => f.handleDivergedOnlyChange(true), (f: Filters) => (f.divergedOnly ? "1" : "")],
  ])("writes %s to the URL, and a remount reads it back", (key, value, change, read) => {
    const first = mount();
    act(() => change(first.result.current));
    expect(lastUrl().get(key)).toBe(value);
    expect(read(mount(lastUrl().toString()).result.current)).toBe(value);
  });

  it("drops a pending search write when the filters are cleared", () => {
    jest.useFakeTimers();
    const { result } = mount();
    act(() => result.current.handleSearchTextChange("abc"));
    act(() => result.current.clearAllFilters());
    mockReplace.mockClear();
    act(() => { jest.advanceTimersByTime(300); });
    expect(mockReplace).not.toHaveBeenCalled();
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
