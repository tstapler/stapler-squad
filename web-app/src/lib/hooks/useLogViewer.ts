"use client";

import {
  useState,
  useRef,
  useCallback,
  useEffect,
  useMemo,
  startTransition,
} from "react";
import type { VirtuosoHandle } from "react-virtuoso";
import { createClient } from "@connectrpc/connect";
import { getConnectTransport } from "@/lib/api/transport";
import { SessionService } from "@/gen/session/v1/session_pb";
import type { LogEntry as ProtoLogEntry } from "@/gen/session/v1/session_pb";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useLiveTail } from "./useLiveTail";
import { countSince, oldestMillis, pollStart, unseenLines } from "@/lib/logs/tailCursor";
import { detectLevel } from "@/lib/logs/logParser";
import type { LogLevel } from "@/lib/logs/logParser";

export type { LogLevel };

export interface LogEntry {
  id: string;
  timestamp: string;
  level: LogLevel;
  message: string;
  raw: string;
}

export interface LogViewerTimeRange {
  start: Date;
  /** Omit for a relative window ("Last 1 hour") that live tail keeps following. */
  end?: Date;
}

export interface LogViewerOptions {
  /** Restrict fetches to this time range. Omit for "most recent N" (default behavior). */
  timeRange?: LogViewerTimeRange;
  /** Max entries to fetch per request (default: 200). */
  limit?: number;
}

export interface LogViewerState {
  logs: LogEntry[];
  isFollowing: boolean;
  searchQuery: string;
  setSearchQuery: (q: string) => void;
  levelFilters: string[];
  setLevelFilters: (l: string[]) => void;
  matchCount: number;
  totalCount: number;
  toggleRow: (i: number) => void;
  expandedRowIndex: number | null;
  selectedRowIndex: number | null;
  setSelectedRowIndex: (i: number | null) => void;
  jumpToLatest: () => void;
  queuedNewLineCount: number;
  onAtBottomStateChange: (atBottom: boolean) => void;
  virtuosoRef: React.RefObject<VirtuosoHandle | null>;
  liveTailEnabled: boolean;
  setLiveTailEnabled: (enabled: boolean) => void;
  /** Raw proto entries matching the current search/level filters — for export and pattern analysis. */
  rawEntries: ProtoLogEntry[];
  /** Total entries matching the current filters on the server (not just what's been fetched). */
  serverTotalCount: number;
  /** Timestamp of the last successful fetch (initial or live-tail poll). */
  lastRefresh: Date | null;
  /** Message from the most recent failed fetch, or null if the last fetch succeeded. */
  error: string | null;
  /** Re-runs the initial fetch — for a manual "Refresh" action. */
  refresh: () => void;
}

interface DisplayLogEntry {
  display: LogEntry;
  raw: ProtoLogEntry;
}

function mapLevel(raw: string): LogLevel {
  const upper = raw.toUpperCase();
  if (upper === "ERROR" || upper === "ERR") return "ERROR";
  if (upper === "WARN" || upper === "WARNING") return "WARN";
  if (upper === "INFO") return "INFO";
  if (upper === "DEBUG") return "DEBUG";
  if (upper === "TRACE") return "TRACE";
  return detectLevel(raw);
}

let entryCounter = 0;
function makeId() {
  return `log-${++entryCounter}`;
}

function toDisplayEntry(e: ProtoLogEntry): DisplayLogEntry {
  return {
    display: {
      id: makeId(),
      timestamp: e.timestamp
        ? new Date(Number(e.timestamp.seconds) * 1000).toISOString()
        : new Date().toISOString(),
      level: mapLevel(e.level),
      message: e.message,
      raw: e.message,
    },
    raw: e,
  };
}

/** One request per poll: paging by offset skips lines when writes land out of timestamp order. */
const POLL_LIMIT = 2000;
/** Lines kept in the browser while following; a paused reader gets PAUSED_HELD_FACTOR times more. */
const MAX_HELD_LINES = 2000;
const PAUSED_HELD_FACTOR = 5;

export function useLogViewer(
  source: "app" | "session",
  sessionId?: string,
  options?: LogViewerOptions,
): LogViewerState {
  const fetchLimit = options?.limit ?? 200;
  const timeRange = options?.timeRange;
  // Time range as primitives so it can sit in a dependency array without a
  // new-object-every-render identity problem (callers often build the Date
  // objects inline).
  const timeRangeStartMs = timeRange?.start.getTime();
  const timeRangeEndMs = timeRange?.end?.getTime();

  // --- Core log storage: mutable ref + version counter for O(1) appending ---
  // Each display entry is paired with its raw proto counterpart in one
  // record, so filtering can never desync the two the way two independently
  // maintained parallel arrays could.
  const entriesRef = useRef<DisplayLogEntry[]>([]);
  const [version, setVersion] = useState(0);
  const [serverTotalCount, setServerTotalCount] = useState(0);
  const [lastRefresh, setLastRefresh] = useState<Date | null>(null);
  const [error, setError] = useState<string | null>(null);

  // --- Search and filter ---
  const [searchQuery, setSearchQuery] = useState("");
  const [levelFilters, setLevelFilters] = useState<string[]>([]);

  // --- Expansion ---
  const [expandedRowIndex, setExpandedRowIndex] = useState<number | null>(null);

  // --- Selection (keyboard row navigation) ---
  const [selectedRowIndex, setSelectedRowIndex] = useState<number | null>(null);

  // --- Live-tail pause state machine ---
  const [isFollowing, setIsFollowing] = useState(true);
  /** How many lines were held when the reader paused; null while following. */
  const pauseMarkRef = useRef<number | null>(null);
  /** Lines fetched but not appended because appending would disturb a paused reader's view. */
  const [pending, setPending] = useState<DisplayLogEntry[]>([]);

  // --- Live-tail toggle ---
  const [liveTailEnabled, setLiveTailEnabled] = useState(true);

  const matchesFilter = useCallback(
    (e: LogEntry) => {
      if (searchQuery && !e.message.toLowerCase().includes(searchQuery.toLowerCase())) return false;
      if (levelFilters.length > 0 && !levelFilters.includes("ALL") && !levelFilters.includes(e.level)) return false;
      return true;
    },
    [searchQuery, levelFilters],
  );
  const matchesRef = useRef(matchesFilter);
  useEffect(() => {
    matchesRef.current = matchesFilter;
  }, [matchesFilter]);

  // --- Virtuoso ref for programmatic scroll ---
  const virtuosoRef = useRef<VirtuosoHandle | null>(null);

  // --- ConnectRPC client ---
  const clientRef = useRef<ReturnType<typeof createClient<typeof SessionService>> | null>(null);

  useEffect(() => {
    clientRef.current = createClient(SessionService, getConnectTransport());
  }, []);

  // A generation is one initial fetch (mount, refresh, source or range change). Polls only run
  // for a generation whose initial fetch has landed, and answers from older ones are dropped.
  const generationRef = useRef(0);
  const seededRef = useRef(0);
  const loadingRef = useRef(false);
  /** Oldest held timestamp once older lines were left behind; polls never reach before it. */
  const floorRef = useRef<number | undefined>(undefined);

  // --- Initial fetch ---
  const fetchInitialLogs = useCallback(async () => {
    if (!clientRef.current) return;
    const generation = ++generationRef.current;
    loadingRef.current = true;
    try {
      const response = await clientRef.current.getLogs({
        limit: fetchLimit,
        offset: 0,
        sessionId: source === "session" ? sessionId : undefined,
        startTime: timeRangeStartMs !== undefined ? timestampFromDate(new Date(timeRangeStartMs)) : undefined,
        endTime: timeRangeEndMs !== undefined ? timestampFromDate(new Date(timeRangeEndMs)) : undefined,
        // No level filter, here or when polling: levels are filtered client-side.
      });
      if (generation !== generationRef.current) return;
      // GetLogs answers newest-first; the viewer is a tail (newest at the bottom).
      const protoEntries = [...(response.entries ?? [])].reverse();
      seededRef.current = generation;
      floorRef.current = response.hasMore ? oldestMillis(protoEntries) : undefined;
      entriesRef.current = protoEntries.map(toDisplayEntry);
      if (pauseMarkRef.current !== null) pauseMarkRef.current = protoEntries.length;
      setPending([]);
      setServerTotalCount(response.totalCount ?? protoEntries.length);
      setLastRefresh(new Date());
      setError(null);
      setVersion((v) => v + 1);
    } catch (err) {
      if (generation !== generationRef.current) return;
      setError(err instanceof Error ? err.message : "Failed to load logs");
    } finally {
      if (generation === generationRef.current) loadingRef.current = false;
    }
  }, [source, sessionId, fetchLimit, timeRangeStartMs, timeRangeEndMs]);

  useEffect(() => {
    void fetchInitialLogs();
  }, [fetchInitialLogs]);

  // --- Live-tail polling: fetch incremental logs ---
  const isFollowingRef = useRef(isFollowing);
  useEffect(() => {
    isFollowingRef.current = isFollowing;
  }, [isFollowing]);

  const followCap = Math.max(fetchLimit, MAX_HELD_LINES);

  // Appends lines, dropping the oldest beyond the cap and keeping row indices on the same lines.
  const appendLines = useCallback((lines: ProtoLogEntry[]) => {
    const held = [...entriesRef.current, ...lines.map(toDisplayEntry)];
    const cap = followCap * (isFollowingRef.current ? 1 : PAUSED_HELD_FACTOR);
    const dropped = held.splice(0, Math.max(held.length - cap, 0));
    entriesRef.current = held;
    if (dropped.length === 0) return;
    floorRef.current = oldestMillis(held.map((e) => e.raw));
    const rows = dropped.filter((e) => matchesRef.current(e.display)).length;
    const shift = (i: number | null) => (i === null || i < rows ? null : i - rows);
    setExpandedRowIndex(shift);
    setSelectedRowIndex(shift);
  }, [followCap]);

  // Resolves false when nothing arrived; useLiveTail backs off while it does.
  const fetchNewLogs = useCallback(async (): Promise<boolean> => {
    const client = clientRef.current;
    if (!client) return false;
    // A window with a fixed end is historical: polling would pull in entries
    // outside it, so the live-tail toggle is a no-op until the end is cleared.
    if (timeRangeEndMs !== undefined) return false;
    const generation = generationRef.current;
    if (seededRef.current !== generation) {
      if (loadingRef.current) return true; // stay at the base interval until it lands
      await fetchInitialLogs(); // the initial fetch failed: retry it
      return false;
    }
    try {
      const held = entriesRef.current.map((e) => e.raw);
      const startTime = pollStart(held, timeRangeStartMs, floorRef.current);
      const response = await client.getLogs({
        sessionId: source === "session" ? sessionId : undefined,
        startTime,
        limit: POLL_LIMIT,
        offset: 0,
      });
      if (generation !== generationRef.current) return false;
      const polled = [...(response.entries ?? [])].reverse();
      setLastRefresh(new Date());
      setError(null);
      const fresh = unseenLines(held, polled, startTime);
      if (fresh.length === 0) return false;

      // More matched than one poll returns and none overlap the buffer: lines are missing between.
      const gap = response.hasMore && held.length > 0 && fresh.length === polled.length;
      // A paused reader's view is neither trimmed nor given a hole: wait for them to resume. The
      // cursor stays put, so the same lines are fetched again.
      if (!isFollowingRef.current && (gap || held.length + fresh.length > followCap * PAUSED_HELD_FACTOR)) {
        setPending(fresh.map(toDisplayEntry));
        return true;
      }
      // Following across a gap re-seeds the buffer with the newest lines.
      if (gap) {
        entriesRef.current = [];
        floorRef.current = oldestMillis(fresh);
        setExpandedRowIndex(null);
        setSelectedRowIndex(null);
      }
      appendLines(fresh);
      startTransition(() => {
        setPending([]);
        setVersion((v) => v + 1);
        const added = gap ? response.totalCount - countSince(held, startTime) : fresh.length;
        setServerTotalCount((total) => total + added);
      });
      return true;
    } catch (err) {
      if (generation !== generationRef.current) return false;
      setError(err instanceof Error ? err.message : "Failed to refresh logs");
      return false;
    }
  }, [source, sessionId, timeRangeStartMs, timeRangeEndMs, fetchInitialLogs, appendLines, followCap]);

  const [_liveTailState, _liveTailControls] = useLiveTail(fetchNewLogs, {
    enabled: liveTailEnabled,
    interval: 2000,
  });

  // --- At-bottom state change: drive follow/pause state machine ---
  const onAtBottomStateChange = useCallback((atBottom: boolean) => {
    if (atBottom) {
      pauseMarkRef.current = null;
      setPending([]);
    } else {
      pauseMarkRef.current ??= entriesRef.current.length;
    }
    setIsFollowing(atBottom);
  }, []);

  // --- Jump to latest ---
  const jumpToLatest = useCallback(() => {
    pauseMarkRef.current = null;
    setPending([]);
    setIsFollowing(true);
    virtuosoRef.current?.scrollToIndex({ index: "LAST", behavior: "smooth" });
  }, []);

  // --- Row toggle (accordion) ---
  const toggleRow = useCallback((i: number) => {
    setExpandedRowIndex((prev) => (prev === i ? null : i));
  }, []);

  // --- Derived: filtered entries (display + raw stay paired since they're
  // filtered together as one record, not as two independently-indexed arrays) ---
  const filteredEntries = useMemo(() => {
    // version is the cache key — reading entriesRef.current here is intentional
    // eslint-disable-next-line @typescript-eslint/no-unused-expressions
    version;
    return entriesRef.current.filter((e) => matchesFilter(e.display));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [version, matchesFilter]);

  const filteredLogs = useMemo(() => filteredEntries.map((e) => e.display), [filteredEntries]);
  const filteredRawEntries = useMemo(() => filteredEntries.map((e) => e.raw), [filteredEntries]);

  // Lines that arrived since the reader paused and pass the current filters.
  const queuedNewLineCount = useMemo(() => {
    // eslint-disable-next-line @typescript-eslint/no-unused-expressions
    version;
    const mark = pauseMarkRef.current;
    if (isFollowing || mark === null) return 0;
    return [...entriesRef.current.slice(mark), ...pending].filter((e) => matchesFilter(e.display)).length;
  }, [version, pending, matchesFilter, isFollowing]);

  const refresh = useCallback(() => {
    void fetchInitialLogs();
  }, [fetchInitialLogs]);

  return {
    logs: filteredLogs,
    isFollowing,
    searchQuery,
    setSearchQuery,
    levelFilters,
    setLevelFilters,
    matchCount: searchQuery ? filteredLogs.length : 0,
    totalCount: entriesRef.current.length,
    toggleRow,
    expandedRowIndex,
    selectedRowIndex,
    setSelectedRowIndex,
    jumpToLatest,
    queuedNewLineCount,
    onAtBottomStateChange,
    virtuosoRef,
    liveTailEnabled,
    setLiveTailEnabled,
    rawEntries: filteredRawEntries,
    serverTotalCount,
    lastRefresh,
    error,
    refresh,
  };
}
