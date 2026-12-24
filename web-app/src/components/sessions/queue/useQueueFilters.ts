"use client";
// +feature: review-queue-severity-sort-filter

import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import type { AttentionReason, Priority } from "@/gen/session/v1/types_pb";
import { GroupingStrategy } from "@/lib/grouping/strategies";
import { useFilterState } from "@/lib/hooks/useFilterState";

export type SortField = "default" | "severity" | "priority" | "age" | "diffSize" | "name";
export type PrFilter = "all" | "has-pr" | "no-pr";

// URL query param keys, persisted/restored via useFilterState for shareable/bookmarkable filter state.
// The `*Exclude` keys hold the exclude side of each dimension's include/exclude/neutral cycle.
export const FILTER_URL_KEYS = [
  "priority",
  "priorityExclude",
  "reason",
  "reasonExclude",
  "severity",
  "severityExclude",
  "program",
  "programExclude",
  "category",
  "categoryExclude",
  "tag",
  "tagExclude",
  "pr",
  "diverged",
  "q",
  "sort",
  "dir",
  "group",
] as const;

type FilterUrlKey = (typeof FILTER_URL_KEYS)[number];

// Grouping strategies that map onto fields ReviewItem actually carries (no project/workflow/session-type data).
export const REVIEW_GROUPING_STRATEGIES = [
  GroupingStrategy.None,
  GroupingStrategy.Category,
  GroupingStrategy.Tag,
  GroupingStrategy.Branch,
  GroupingStrategy.Program,
  GroupingStrategy.Status,
];

export const SORT_FIELDS: SortField[] = ["severity", "priority", "age", "diffSize", "name"];

// The baseline default sort (AC3: severity-first). Referenced everywhere "severity is the
// no-filter-applied sort" matters (initial state fallback, URL suppression, clear-all reset,
// active-filter-count exemption) so a future change to the default only needs one edit.
export const DEFAULT_SORT_FIELD: SortField = "severity";

// Sentinel Set/URL member for "risk_level metadata key absent" — kept distinct from the
// literal empty string since parseStrSet/joinSet drop empty strings on the comma-joined
// URL round trip. Never confused with a real RiskLevel value.
export const UNRECORDED_SEVERITY = "unrecorded";

// The 4 known RiskLevel values plus UNRECORDED_SEVERITY, in default-sort-order — drives the
// severity filter chip set. Unrecorded gets its own chip (design/ux.md Surface 3) rather than
// being omitted, since an unrecorded-severity item must still be reachable via the filter UI.
export const SEVERITY_FILTER_VALUES = ["critical", "high", "medium", "low", UNRECORDED_SEVERITY] as const;

// The known, filterable RiskLevel values (SEVERITY_FILTER_VALUES minus the sentinel) —
// derived once so severityFilterKey and SEVERITY_FILTER_VALUES can't drift apart.
const KNOWN_RISK_LEVELS = new Set<string>(SEVERITY_FILTER_VALUES.filter((v) => v !== UNRECORDED_SEVERITY));

// Buckets any value outside the known RiskLevel set (absent, "", or an unrecognized future
// value) into UNRECORDED_SEVERITY, so every item is always reachable through one of the
// SEVERITY_FILTER_VALUES chips — a future/unrecognized risk_level can't become its own
// unfilterable key (PR #411 review finding).
export function severityFilterKey(riskLevel: string | undefined): string {
  return riskLevel && KNOWN_RISK_LEVELS.has(riskLevel) ? riskLevel : UNRECORDED_SEVERITY;
}

function joinSet(set: Set<string> | Set<number>): string | undefined {
  return set.size > 0 ? [...set].join(",") : undefined;
}

function parseNumSet(v: string | undefined): Set<number> {
  return new Set(
    v
      ? v
          .split(",")
          .filter(Boolean)
          .map(Number)
          .filter((n) => Number.isFinite(n))
      : []
  );
}

function parseStrSet(v: string | undefined): Set<string> {
  return new Set(v ? v.split(",").filter(Boolean) : []);
}

// Resolves the initial sortField from the URL. "default" (natural queue order) is a valid,
// explicitly-selectable SortField that SORT_FIELDS deliberately excludes (it's the pre-AC3
// baseline this feature replaced) — checked first so an old bookmarked `?sort=default` URL
// still round-trips. Any other missing/unrecognized value falls back to DEFAULT_SORT_FIELD.
function resolveInitialSortField(urlSort: string | undefined): SortField {
  if (urlSort === "default") return "default";
  if (urlSort && (SORT_FIELDS as string[]).includes(urlSort)) return urlSort as SortField;
  return DEFAULT_SORT_FIELD;
}

// Cycles a single value through neutral -> include -> exclude -> neutral across a paired
// include/exclude Set for one filter dimension. Each Set stays mutually exclusive for any
// given value (a value is never in both at once).
function cycleFilterValue<T>(
  include: Set<T>,
  exclude: Set<T>,
  value: T
): { include: Set<T>; exclude: Set<T> } {
  const nextInclude = new Set(include);
  const nextExclude = new Set(exclude);
  if (include.has(value)) {
    nextInclude.delete(value);
    nextExclude.add(value);
  } else if (exclude.has(value)) {
    nextExclude.delete(value);
  } else {
    nextInclude.add(value);
  }
  return { include: nextInclude, exclude: nextExclude };
}

// Counts distinct non-empty values of `pick(item)` (string or string[]) across items, sorted by frequency desc.
function countByField(items: ReviewItem[], pick: (item: ReviewItem) => string | string[]): [string, number][] {
  const counts = new Map<string, number>();
  for (const item of items) {
    const values = pick(item);
    for (const v of Array.isArray(values) ? values : [values]) {
      if (!v) continue;
      counts.set(v, (counts.get(v) ?? 0) + 1);
    }
  }
  return [...counts.entries()].sort((a, b) => b[1] - a[1]);
}

/**
 * The review queue's filter/sort/group state, persisted to URL query params (shareable/bookmarkable):
 * seeded once from the URL on mount, local state is the source of truth thereafter.
 */
export function useQueueFilters(allItems: ReviewItem[]) {
  const { filterState: urlFilters, setFilter: setUrlFilter, clearFilters: clearUrlFilters } = useFilterState(FILTER_URL_KEYS);

  // Combinable multi-select filters — each dimension is a Set; empty Set = "no filter applied".
  // Each also has a paired `*Exclude` Set (neutral -> include -> exclude -> neutral cycle,
  // see cycleFilterValue) so a value can be explicitly hidden rather than only included.
  const [priorityFilter, setPriorityFilter] = useState<Set<Priority>>(() => parseNumSet(urlFilters.priority) as Set<Priority>);
  const [priorityExcludeFilter, setPriorityExcludeFilter] = useState<Set<Priority>>(() => parseNumSet(urlFilters.priorityExclude) as Set<Priority>);
  const [reasonFilter, setReasonFilter] = useState<Set<AttentionReason>>(() => parseNumSet(urlFilters.reason) as Set<AttentionReason>);
  const [reasonExcludeFilter, setReasonExcludeFilter] = useState<Set<AttentionReason>>(() => parseNumSet(urlFilters.reasonExclude) as Set<AttentionReason>);
  const [severityFilter, setSeverityFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.severity));
  const [severityExcludeFilter, setSeverityExcludeFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.severityExclude));
  const [programFilter, setProgramFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.program));
  const [programExcludeFilter, setProgramExcludeFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.programExclude));
  const [categoryFilter, setCategoryFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.category));
  const [categoryExcludeFilter, setCategoryExcludeFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.categoryExclude));
  const [tagFilter, setTagFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.tag));
  const [tagExcludeFilter, setTagExcludeFilter] = useState<Set<string>>(() => parseStrSet(urlFilters.tagExclude));
  const [prFilter, setPrFilter] = useState<PrFilter>(() =>
    urlFilters.pr === "has-pr" || urlFilters.pr === "no-pr" ? urlFilters.pr : "all"
  );
  const [divergedOnly, setDivergedOnly] = useState(() => urlFilters.diverged === "1");
  const [searchText, setSearchText] = useState(() => urlFilters.q ?? "");
  // Default sort is "severity" (highest risk first, AC3) — "default" (natural
  // server/queue order) remains a selectable option but is no longer the fallback when no
  // sort param is present in the URL.
  const [sortField, setSortField] = useState<SortField>(() => resolveInitialSortField(urlFilters.sort));
  const [sortDirection, setSortDirection] = useState<"asc" | "desc">(() => (urlFilters.dir === "desc" ? "desc" : "asc"));
  const [groupingStrategy, setGroupingStrategy] = useState<GroupingStrategy>(() =>
    urlFilters.group && REVIEW_GROUPING_STRATEGIES.includes(urlFilters.group as GroupingStrategy)
      ? (urlFilters.group as GroupingStrategy)
      : GroupingStrategy.None
  );

  // Distinct values available for the Program/Category/Tag multi-select filters,
  // with counts computed from the full (unfiltered) queue.
  // Per-severity-value counts (including the UNRECORDED_SEVERITY bucket) for the filter
  // chip counts — computed client-side from the unfiltered queue, mirroring availablePrograms.
  const bySeverity = useMemo(() => {
    const counts = new Map<string, number>();
    for (const item of allItems) {
      const key = severityFilterKey(item.metadata?.["risk_level"]);
      counts.set(key, (counts.get(key) ?? 0) + 1);
    }
    return counts;
  }, [allItems]);

  const availablePrograms = useMemo(() => countByField(allItems, (i) => i.program), [allItems]);
  const availableCategories = useMemo(() => countByField(allItems, (i) => i.category), [allItems]);
  const availableTags = useMemo(() => countByField(allItems, (i) => i.tags), [allItems]);

  // One generic builder for the six include/exclude dimensions: cycle the value, write both
  // resulting Sets to state, and persist both to the URL.
  function makeFilterCycleHandler<T extends string | number>(
    include: Set<T>,
    exclude: Set<T>,
    setInclude: (s: Set<T>) => void,
    setExclude: (s: Set<T>) => void,
    includeKey: FilterUrlKey,
    excludeKey: FilterUrlKey
  ): (value: T) => void {
    return (value: T) => {
      const next = cycleFilterValue(include, exclude, value);
      setInclude(next.include);
      setExclude(next.exclude);
      setUrlFilter(includeKey, joinSet(next.include as Set<string> | Set<number>));
      setUrlFilter(excludeKey, joinSet(next.exclude as Set<string> | Set<number>));
    };
  }

  const handleFilterByPriority = makeFilterCycleHandler(
    priorityFilter, priorityExcludeFilter, setPriorityFilter, setPriorityExcludeFilter, "priority", "priorityExclude"
  );

  const handleFilterByReason = makeFilterCycleHandler(
    reasonFilter, reasonExcludeFilter, setReasonFilter, setReasonExcludeFilter, "reason", "reasonExclude"
  );

  const handleFilterBySeverity = makeFilterCycleHandler(
    severityFilter, severityExcludeFilter, setSeverityFilter, setSeverityExcludeFilter, "severity", "severityExclude"
  );

  const handleFilterByProgram = makeFilterCycleHandler(
    programFilter, programExcludeFilter, setProgramFilter, setProgramExcludeFilter, "program", "programExclude"
  );

  const handleFilterByCategory = makeFilterCycleHandler(
    categoryFilter, categoryExcludeFilter, setCategoryFilter, setCategoryExcludeFilter, "category", "categoryExclude"
  );

  const handleFilterByTag = makeFilterCycleHandler(
    tagFilter, tagExcludeFilter, setTagFilter, setTagExcludeFilter, "tag", "tagExclude"
  );

  const handlePrFilterChange = (value: PrFilter) => {
    setPrFilter(value);
    setUrlFilter("pr", value === "all" ? undefined : value);
  };

  const handleDivergedOnlyChange = (value: boolean) => {
    setDivergedOnly(value);
    setUrlFilter("diverged", value ? "1" : undefined);
  };

  // Local `searchText` state updates immediately so filtering stays responsive on every
  // keystroke, but the URL write (which triggers router.replace()) is debounced to avoid
  // a history/navigation update per character typed.
  const searchDebounceRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const handleSearchTextChange = (value: string) => {
    setSearchText(value);
    if (searchDebounceRef.current) {
      clearTimeout(searchDebounceRef.current);
    }
    searchDebounceRef.current = setTimeout(() => {
      setUrlFilter("q", value || undefined);
    }, 300);
  };

  useEffect(() => {
    return () => {
      if (searchDebounceRef.current) {
        clearTimeout(searchDebounceRef.current);
      }
    };
  }, []);

  const handleSortFieldChange = (value: SortField) => {
    setSortField(value);
    // DEFAULT_SORT_FIELD is omitted from the URL like "default" used to be, so a plain/
    // no-param URL still resolves to severity sort via resolveInitialSortField's fallback.
    setUrlFilter("sort", value === DEFAULT_SORT_FIELD ? undefined : value);
  };

  const handleSortDirectionChange = (value: "asc" | "desc") => {
    setSortDirection(value);
    setUrlFilter("dir", value === "asc" ? undefined : value);
  };

  const handleGroupingStrategyChange = (value: GroupingStrategy) => {
    setGroupingStrategy(value);
    setUrlFilter("group", value === GroupingStrategy.None ? undefined : value);
  };

  const clearAllFilters = useCallback(() => {
    if (searchDebounceRef.current) {
      clearTimeout(searchDebounceRef.current);
      searchDebounceRef.current = null;
    }
    setPriorityFilter(new Set());
    setPriorityExcludeFilter(new Set());
    setReasonFilter(new Set());
    setReasonExcludeFilter(new Set());
    setSeverityFilter(new Set());
    setSeverityExcludeFilter(new Set());
    setProgramFilter(new Set());
    setProgramExcludeFilter(new Set());
    setCategoryFilter(new Set());
    setCategoryExcludeFilter(new Set());
    setTagFilter(new Set());
    setTagExcludeFilter(new Set());
    setPrFilter("all");
    setDivergedOnly(false);
    setSearchText("");
    setSortField(DEFAULT_SORT_FIELD);
    setSortDirection("asc");
    setGroupingStrategy(GroupingStrategy.None);
    clearUrlFilters();
  }, [clearUrlFilters]);

  const activeFilterCount =
    priorityFilter.size +
    priorityExcludeFilter.size +
    reasonFilter.size +
    reasonExcludeFilter.size +
    severityFilter.size +
    severityExcludeFilter.size +
    programFilter.size +
    programExcludeFilter.size +
    categoryFilter.size +
    categoryExcludeFilter.size +
    tagFilter.size +
    tagExcludeFilter.size +
    (prFilter !== "all" ? 1 : 0) +
    (divergedOnly ? 1 : 0) +
    (searchText.trim() ? 1 : 0) +
    // Only count as an active filter when the user has deviated from DEFAULT_SORT_FIELD
    // (mirrors "default"'s old exemption before this feature).
    (sortField !== DEFAULT_SORT_FIELD ? 1 : 0) +
    (groupingStrategy !== GroupingStrategy.None ? 1 : 0);

  return {
    priorityFilter, priorityExcludeFilter, reasonFilter, reasonExcludeFilter,
    severityFilter, severityExcludeFilter, programFilter, programExcludeFilter,
    categoryFilter, categoryExcludeFilter, tagFilter, tagExcludeFilter,
    prFilter, divergedOnly, searchText, sortField, sortDirection, groupingStrategy,
    handleFilterByPriority, handleFilterByReason, handleFilterBySeverity,
    handleFilterByProgram, handleFilterByCategory, handleFilterByTag,
    handlePrFilterChange, handleDivergedOnlyChange, handleSearchTextChange,
    handleSortFieldChange, handleSortDirectionChange, handleGroupingStrategyChange,
    bySeverity, availablePrograms, availableCategories, availableTags,
    activeFilterCount, clearAllFilters,
  };
}
