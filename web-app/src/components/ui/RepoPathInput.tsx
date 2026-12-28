"use client";

import { useState, useCallback, useRef, useEffect, useLayoutEffect, useMemo, useId } from "react";
import { usePathCompletions } from "@/lib/hooks/usePathCompletions";
import { useSessionRepoPaths } from "@/lib/hooks/useSessionRepoPaths";
import { useGitHubEnterpriseHosts } from "@/lib/hooks/useGitHubEnterpriseHosts";
import {
  useRepoPathSuggestions,
  normalizePath,
  type RepoPathWorktreeInfo,
} from "@/lib/hooks/useRepoPathSuggestions";
import { PathCompletionDropdown, type CompletionEntry } from "@/components/ui/PathCompletionDropdown";
import { isGitHubRef, parseGitHubRef, getRepoFullName } from "@/lib/github/urlParser";
import * as styles from "./RepoPathInput.css";

interface RepoPathInputProps {
  id?: string;
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  error?: string;
  placeholder?: string;
  required?: boolean;
  /** Optional helper text rendered under the input, e.g. explaining the expected format. */
  hint?: string;
  /**
   * When true, live-detect a GitHub URL/shorthand in the value and render an
   * inline confirmation of what will happen on save (clone to a local path),
   * instead of leaving the user to guess whether a pasted URL is supported.
   */
  detectGitHubUrl?: boolean;
  /** Called (in addition to onChange) when an entry is picked from the dropdown, not on every keystroke. */
  onSelect?: (entry: CompletionEntry) => void;
  /** Accessible name when there is no associated <label>. */
  "aria-label"?: string;
  /** Fired on Enter when no dropdown entry is highlighted (Enter then belongs to the surrounding form/row). */
  onEnter?: () => void;
  "data-testid"?: string;
}

const MAX_HISTORY = 5;

/** Visible top and bottom of the nearest scrolling ancestor, limited to the viewport. */
function scrollParentBounds(el: HTMLElement): { top: number; bottom: number } {
  for (let parent = el.parentElement; parent; parent = parent.parentElement) {
    const { overflow, overflowY } = window.getComputedStyle(parent);
    if (/auto|scroll/.test(`${overflow} ${overflowY}`)) {
      const rect = parent.getBoundingClientRect();
      return { top: Math.max(rect.top, 0), bottom: Math.min(rect.bottom, window.innerHeight) };
    }
  }
  return { top: 0, bottom: window.innerHeight };
}

const DROPDOWN_GAP_PX = 2; // matches dropdownWrapper's offset from the field

/** True when the list fits above but not below: rows pushed off a scroll box's top are unreachable. */
function shouldOpenAbove(field: HTMLElement, listHeight: number): boolean {
  const rect = field.getBoundingClientRect();
  const bounds = scrollParentBounds(field);
  const below = bounds.bottom - rect.bottom;
  const needed = listHeight + DROPDOWN_GAP_PX;
  return needed > below && needed <= rect.top - bounds.top;
}

function tildeAbbreviate(p: string): string {
  const m = p.match(/^(\/(?:Users|home)\/[^/]+)(\/.*)?$/);
  return m ? `~${m[2] ?? ""}` : p;
}

function makeHistoryEntry(p: string, worktreeOf?: string): CompletionEntry {
  return {
    name: tildeAbbreviate(p),
    path: p,
    isDirectory: true,
    isHistory: true,
    ...(worktreeOf ? { isWorktree: true, rootLabel: tildeAbbreviate(worktreeOf) } : {}),
  };
}

/**
 * Groups history candidates by resolved repo root. The root is synthesized
 * into the list even when no session is currently rooted there (AC2).
 */
interface RepoGroup {
  rootPath: string | null;
  discoveredRoot: string | null;
  members: string[];
}

function groupByResolvedRoot(
  paths: string[],
  resolutions: Map<string, RepoPathWorktreeInfo>
): { groupOrder: string[]; groups: Map<string, RepoGroup> } {
  const groupOrder: string[] = [];
  const groups = new Map<string, RepoGroup>();

  for (const p of paths) {
    const info = resolutions.get(normalizePath(p));
    const groupKey = info ? info.rootPath : normalizePath(p);

    let group = groups.get(groupKey);
    if (!group) {
      group = { rootPath: null, discoveredRoot: info?.rootPath ?? null, members: [] };
      groups.set(groupKey, group);
      groupOrder.push(groupKey);
    }

    if (!info || info.isMain) {
      group.rootPath = p;
    } else {
      group.members.push(p);
    }
  }

  return { groupOrder, groups };
}

function buildGroupedHistoryEntries(
  paths: string[],
  resolutions: Map<string, RepoPathWorktreeInfo>
): CompletionEntry[] {
  const { groupOrder, groups } = groupByResolvedRoot(paths, resolutions);

  const entries: CompletionEntry[] = [];
  for (const groupKey of groupOrder) {
    const group = groups.get(groupKey);
    if (!group) continue;
    if (group.rootPath) {
      entries.push(makeHistoryEntry(group.rootPath));
    } else if (group.discoveredRoot) {
      entries.push(makeHistoryEntry(group.discoveredRoot));
    }
    for (const member of group.members) {
      const info = resolutions.get(normalizePath(member));
      entries.push(makeHistoryEntry(member, info?.rootPath));
    }
  }
  return entries;
}

export function RepoPathInput({
  id: idProp,
  value,
  onChange,
  disabled = false,
  error,
  placeholder = "/path/to/repo",
  required = false,
  hint,
  detectGitHubUrl = false,
  onSelect,
  "aria-label": ariaLabel,
  onEnter,
  "data-testid": testId,
}: RepoPathInputProps) {
  const generatedId = useId();
  const id = idProp ?? generatedId;
  const listboxId = `${id}-listbox`;

  const [open, setOpen] = useState(false);
  const [selectedIndex, setSelectedIndex] = useState(-1);
  const containerRef = useRef<HTMLDivElement>(null);
  const dropdownRef = useRef<HTMLDivElement>(null);
  const [placementAbove, setPlacementAbove] = useState(false);

  const historyPaths = useSessionRepoPaths();
  const { entries: fsEntries, isLoading } = usePathCompletions(value, {
    enabled: value.length > 0,
    directoriesOnly: true,
  });
  const { hosts: enterpriseHosts } = useGitHubEnterpriseHosts();

  const detectedRepo = useMemo(() => {
    if (!detectGitHubUrl || !value.trim() || !isGitHubRef(value, enterpriseHosts)) return null;
    return parseGitHubRef(value, enterpriseHosts);
  }, [detectGitHubUrl, value, enterpriseHosts]);

  const historyCandidates = useMemo(
    () =>
      historyPaths
        .filter((p) => value === "" || p.toLowerCase().includes(value.toLowerCase()))
        .slice(0, MAX_HISTORY),
    [historyPaths, value]
  );

  // `resolutions` is mutated in place as worktree families resolve in the
  // background, so `version` (not `resolutions` itself) is the signal that
  // grouping needs to be recomputed — see useRepoPathSuggestions' doc comment.
  const { resolutions, version } = useRepoPathSuggestions(historyCandidates);

  const { allEntries, historyCount } = useMemo(() => {
    const historyEntries = buildGroupedHistoryEntries(historyCandidates, resolutions);
    const historySet = new Set(historyEntries.map((e) => e.path));

    const fsCompletionEntries: CompletionEntry[] = fsEntries
      .filter((e) => !historySet.has(e.path))
      .map((e) => ({
        name: e.name,
        path: e.path,
        isDirectory: e.isDirectory,
        isHistory: false,
      }));

    return {
      allEntries: [...historyEntries, ...fsCompletionEntries],
      historyCount: historyEntries.length,
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [historyCandidates, resolutions, version, fsEntries]);

  const showDropdown = open && (allEntries.length > 0 || isLoading);

  // Re-measured when the rows change: entries arrive and resolve after open, changing the height.
  useLayoutEffect(() => {
    const container = containerRef.current;
    const dropdown = dropdownRef.current;
    setPlacementAbove(!!container && !!dropdown && shouldOpenAbove(container, dropdown.offsetHeight));
  }, [showDropdown, allEntries, isLoading]);

  const handleSelect = useCallback(
    (entry: CompletionEntry) => {
      onChange(entry.path);
      onSelect?.(entry);
      setOpen(false);
      setSelectedIndex(-1);
    },
    [onChange, onSelect]
  );

  const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      // Focus opens the list, so Tab must close it or it stays over the next control.
      if (e.key === "Tab") {
        setOpen(false);
        setSelectedIndex(-1);
        return;
      }
      if (
        e.key === "Enter" &&
        onEnter &&
        !e.nativeEvent.isComposing &&
        e.keyCode !== 229 && // Safari fires the IME-confirm Enter after compositionend with keyCode 229
        !(open && selectedIndex >= 0 && selectedIndex < allEntries.length)
      ) {
        e.preventDefault();
        setOpen(false);
        onEnter();
        return;
      }
      if (!open) {
        if (e.key === "ArrowDown" || e.key === "ArrowUp") {
          setOpen(true);
        }
        return;
      }
      switch (e.key) {
        case "ArrowDown":
          e.preventDefault();
          setSelectedIndex((i) => Math.min(i + 1, allEntries.length - 1));
          break;
        case "ArrowUp":
          e.preventDefault();
          setSelectedIndex((i) => Math.max(i - 1, -1));
          break;
        case "Enter":
          if (selectedIndex >= 0 && selectedIndex < allEntries.length) {
            e.preventDefault();
            handleSelect(allEntries[selectedIndex]);
          }
          break;
        case "Escape":
          if (showDropdown) {
            // Both calls are required: `e.stopPropagation()` sets React's own
            // `isPropagationStopped` flag, which is what stops the synthetic bubble
            // from reaching an ancestor's own `onKeyDown` (e.g. Omnibar's modal div);
            // `e.nativeEvent.stopImmediatePropagation()` additionally stops the raw
            // native event from reaching a real `document.addEventListener("keydown", ...)`
            // ancestor (e.g. NewShellDialog's cancel-on-Escape listener). Neither call
            // alone covers both ancestor shapes — see RepoPathInput.test.tsx's
            // "does not bubble to a parent's own keydown handler" case. Note:
            // stopImmediatePropagation also blocks any OTHER listener on this same
            // input for this event, not just ancestors — fine today (only one keydown
            // listener lives on this node) but worth remembering before adding a second.
            e.stopPropagation();
            e.nativeEvent.stopImmediatePropagation();
            // Also cancel the default so a native <dialog> doesn't close on this Escape.
            e.preventDefault();
          }
          setOpen(false);
          setSelectedIndex(-1);
          break;
      }
    },
    [open, allEntries, selectedIndex, handleSelect, showDropdown, onEnter]
  );

  useEffect(() => {
    function handleClickOutside(e: MouseEvent) {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        setOpen(false);
        setSelectedIndex(-1);
      }
    }
    document.addEventListener("mousedown", handleClickOutside);
    return () => document.removeEventListener("mousedown", handleClickOutside);
  }, []);

  return (
    <div ref={containerRef} className={styles.container}>
      <input
        id={id}
        type="text"
        className={[styles.input, error ? styles.inputError : ""].filter(Boolean).join(" ")}
        value={value}
        onChange={(e) => {
          onChange(e.target.value);
          setOpen(true);
          setSelectedIndex(-1);
        }}
        onFocus={() => setOpen(true)}
        onKeyDown={handleKeyDown}
        placeholder={placeholder}
        title={value || undefined}
        required={required}
        aria-required={required || undefined}
        aria-invalid={error ? true : undefined}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={showDropdown}
        aria-autocomplete="list"
        aria-controls={showDropdown ? listboxId : undefined}
        aria-activedescendant={
          showDropdown && selectedIndex >= 0
            ? `${listboxId}-option-${selectedIndex}`
            : undefined
        }
        aria-describedby={error ? `${id}-error` : undefined}
        aria-label={ariaLabel}
        disabled={disabled}
        data-testid={testId}
        autoComplete="off"
        spellCheck={false}
      />
      {showDropdown && (
        <div
          ref={dropdownRef}
          className={styles.dropdownWrapper}
          data-testid="repo-path-dropdown"
          data-placement={placementAbove ? "above" : undefined}
        >
          <PathCompletionDropdown
            id={listboxId}
            entries={allEntries}
            selectedIndex={selectedIndex}
            onSelect={handleSelect}
            isLoading={isLoading}
            historyCount={historyCount}
          />
        </div>
      )}
      {detectedRepo ? (
        <span className={styles.githubHint} data-testid="repo-path-github-hint">
          Will clone {getRepoFullName(detectedRepo)} to{" "}
          {`~/.stapler-squad/repos/${detectedRepo.host || "github.com"}/${detectedRepo.owner}/${detectedRepo.repo}`}{" "}
          when you save.
        </span>
      ) : (
        hint && <span className={styles.hint}>{hint}</span>
      )}
    </div>
  );
}
