"use client";

import { useEffect, useRef, useCallback, useState } from "react";
import { createClient } from "@connectrpc/connect";
import { getWatchTransport } from "@/lib/api/transport";
import { UnfinishedWorkService } from "@/gen/session/v1/unfinished_pb";
import type { UnfinishedWorktree } from "@/gen/session/v1/types_pb";
import {
  WatchUnfinishedWorkRequestSchema,
  ScanUnfinishedWorkRequestSchema,
} from "@/gen/session/v1/unfinished_pb";
import { create } from "@bufbuild/protobuf";
import type { Timestamp } from "@bufbuild/protobuf/wkt";

export interface UseUnfinishedWorkReturn {
  worktrees: UnfinishedWorktree[];
  lastScanTime: Date | null;
  isScanning: boolean;
  /** False until the watch delivers a scanCompleted; before that an empty list means nothing. */
  hasScanned: boolean;
  /** Why the watch stopped delivering; cleared by the next event. */
  watchError: string | null;
  triggerScan: () => Promise<void>;
}

/**
 * Hook that subscribes to WatchUnfinishedWork streaming RPC.
 * Maintains a local Map<key, UnfinishedWorktree> and exposes a sorted array.
 * Reconnects automatically on disconnect.
 */
export function useUnfinishedWork(): UseUnfinishedWorkReturn {
  const [worktreeMap, setWorktreeMap] = useState<Map<string, UnfinishedWorktree>>(
    new Map()
  );
  const [lastScanTime, setLastScanTime] = useState<Date | null>(null);
  const [isScanning, setIsScanning] = useState(false);
  const [hasScanned, setHasScanned] = useState(false);
  const [watchError, setWatchError] = useState<string | null>(null);

  const abortRef = useRef<AbortController | null>(null);
  const reconnectTimerRef = useRef<ReturnType<typeof setTimeout> | null>(null);

  const client = createClient(UnfinishedWorkService, getWatchTransport());

  const worktreeKey = (wt: UnfinishedWorktree) =>
    `${wt.repoPath}|${wt.branch}`;

  const startWatch = useCallback(() => {
    if (abortRef.current) {
      abortRef.current.abort();
    }
    const abort = new AbortController();
    abortRef.current = abort;

    (async () => {
      let scanned = false;
      try {
        const req = create(WatchUnfinishedWorkRequestSchema, {});
        const stream = client.watchUnfinishedWork(req, { signal: abort.signal });

        for await (const event of stream) {
          if (abort.signal.aborted) break;
          setWatchError(null);

          if (event.payload.case === "worktreeUpdated") {
            const wt = event.payload.value;
            const key = worktreeKey(wt);
            setWorktreeMap((prev) => {
              const next = new Map(prev);
              next.set(key, wt);
              return next;
            });
          } else if (event.payload.case === "worktreeRemoved") {
            const wt = event.payload.value;
            const key = worktreeKey(wt);
            setWorktreeMap((prev) => {
              const next = new Map(prev);
              next.delete(key);
              return next;
            });
          } else if (event.payload.case === "scanCompleted") {
            const completedAt = event.payload.value.completedAt;
            if (completedAt) {
              const ts = completedAt as Timestamp;
              setLastScanTime(new Date(Number(ts.seconds) * 1000));
            }
            scanned = true;
            setHasScanned(true);
            setIsScanning(false);
          }
        }
        // A clean end is not retried; before a scan it leaves nothing to show.
        if (!abort.signal.aborted && !scanned) setWatchError("the connection closed");
      } catch (err: unknown) {
        if (abort.signal.aborted) return;
        setWatchError(err instanceof Error ? err.message : String(err));
        // Reconnect after 3s on error
        reconnectTimerRef.current = setTimeout(() => {
          if (!abort.signal.aborted) {
            startWatch();
          }
        }, 3000);
      }
    })();
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    startWatch();
    return () => {
      if (abortRef.current) abortRef.current.abort();
      if (reconnectTimerRef.current) clearTimeout(reconnectTimerRef.current);
    };
  }, [startWatch]);

  const triggerScan = useCallback(async () => {
    setIsScanning(true);
    try {
      const req = create(ScanUnfinishedWorkRequestSchema, {});
      // One-shot mutation triggered by an explicit user action ("scan now"),
      // not tied to a mount/effect.
      // abort-signal-exempt
      await client.scanUnfinishedWork(req);
    } catch {
      setIsScanning(false);
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Sort worktrees by lastModified descending
  const worktrees = Array.from(worktreeMap.values()).sort((a, b) => {
    const ta = a.lastModified
      ? Number((a.lastModified as Timestamp).seconds)
      : 0;
    const tb = b.lastModified
      ? Number((b.lastModified as Timestamp).seconds)
      : 0;
    return tb - ta;
  });

  return { worktrees, lastScanTime, isScanning, hasScanned, watchError, triggerScan };
}
