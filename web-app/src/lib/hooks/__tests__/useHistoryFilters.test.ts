import { renderHook, act } from "@testing-library/react";
import type { ClaudeHistoryEntry } from "@/gen/session/v1/session_pb";
import { useHistoryFilters } from "../useHistoryFilters";

const entry = (name: string, branch: string) =>
  ({ id: name, name, branch, project: "", model: "", messageCount: 1 }) as unknown as ClaudeHistoryEntry;

describe("useHistoryFilters branch filter", () => {
  it("re-filters when only the branch filter changes", () => {
    const entries = [entry("a", "main"), entry("b", "feature/login")];
    const { result } = renderHook(() => useHistoryFilters(entries));
    expect(result.current.derived.filteredEntries).toHaveLength(2);

    act(() => result.current.setters.setBranchFilter("LOGIN"));
    expect(result.current.derived.filteredEntries.map((e) => e.name)).toEqual(["b"]);

    act(() => result.current.actions.clearFilters());
    expect(result.current.derived.filteredEntries).toHaveLength(2);
  });
});
