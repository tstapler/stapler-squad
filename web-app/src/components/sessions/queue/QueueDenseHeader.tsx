"use client";
// +feature: review-queue

import type { ReactNode, RefObject } from "react";
import { useOnlineStatus } from "@/lib/hooks/useOnlineStatus";
import { QueueFilterSheet } from "./QueueFilterSheet";
import { QueueOverflowMenu, type QueueMenuEntry } from "./QueueOverflowMenu";
import { QueueStrip } from "./QueueStrip";
import { useQueueStatusSlot } from "./useQueueStatusSlot";

export interface QueueDenseHeaderProps {
  /** Needs-decision items on screen: the one count (design/measurements.md section 4). */
  count: number;
  oldestSeconds: bigint;
  headingRef: RefObject<HTMLHeadingElement | null>;
  filter: { count: number; open: boolean; onOpen: () => void; buttonRef: RefObject<HTMLButtonElement | null> };
  refresh: {
    /** A refresh is failing and the rows on screen are the last good data. */
    failing: boolean;
    lastUpdatedAt: number | null;
    newCount: number;
    busy: boolean;
    onRetry: () => void;
    onShowNew: () => void;
    onRefresh: () => void;
  };
  autoAdvance?: { value: boolean; onChange: (value: boolean) => void };
  skipAll: { count: number; busy: boolean; onSkipAll: () => void } | null;
  onShowShortcuts?: () => void;
  /** The lane chips; rendered only when the page has lanes, so they cost nothing otherwise. */
  lanes?: ReactNode;
}

function compactAge(seconds: bigint): string | undefined {
  const s = Number(seconds);
  if (s <= 300) return undefined; // same threshold as the legacy "Oldest item" callout
  return s < 3600 ? `${Math.floor(s / 60)}m` : `${Math.floor(s / 3600)}h`;
}

/**
 * Dense replacement for the legacy header block (title row, stats, staleness, oldest callout, new-items
 * banner, filter toggle row): one 52 px strip, one status slot, and everything else in the overflow menu.
 */
export function QueueDenseHeader({ count, oldestSeconds, headingRef, filter, refresh, autoAdvance, skipAll, onShowShortcuts, lanes }: QueueDenseHeaderProps) {
  const online = useOnlineStatus();
  const staleSeconds = refresh.failing && refresh.lastUpdatedAt !== null ? Math.max(0, Math.floor((Date.now() - refresh.lastUpdatedAt) / 1000)) : null;
  const status = useQueueStatusSlot({ online, staleSeconds, newCount: refresh.newCount });
  const entries: QueueMenuEntry[] = [
    ...(autoAdvance ? [{ id: "auto", label: "Auto-advance", checked: autoAdvance.value, testId: "queue-menu-auto-advance", onSelect: () => autoAdvance.onChange(!autoAdvance.value) }] : []),
    { id: "refresh", label: "Refresh", disabled: refresh.busy, testId: "queue-menu-refresh", onSelect: refresh.onRefresh },
    ...(skipAll ? [{ id: "skip-all", label: skipAll.busy ? "Skipping…" : `Skip all (${skipAll.count})`, disabled: skipAll.busy || skipAll.count === 0, testId: "skip-all-visible", onSelect: skipAll.onSkipAll }] : []),
    ...(onShowShortcuts ? [{ id: "keys", label: "Keyboard shortcuts", testId: "queue-menu-shortcuts", onSelect: onShowShortcuts }] : []),
  ];
  return (
    <>
      <QueueStrip count={count} oldestLabel={compactAge(oldestSeconds)} activeFilterCount={filter.count} onOpenFilters={filter.onOpen} filterOpen={filter.open}
        filterRef={filter.buttonRef} headingRef={headingRef} status={status}
        onStatusAction={(a) => (a === "retry" ? refresh.onRetry() : refresh.onShowNew())}>
        <QueueOverflowMenu entries={entries} />
      </QueueStrip>
      {lanes}
    </>
  );
}

interface FilterShellProps {
  dense: boolean;
  open: boolean;
  activeCount: number;
  onClear: () => void;
  onClose: () => void;
  returnFocusRef: RefObject<HTMLElement | null>;
  /** The existing filter controls, already gated on `open`. */
  children: ReactNode;
}

/** Wraps the existing filter controls in the bottom sheet when dense; legacy renders them in place, unchanged. */
export function QueueFilterShell({ dense, open, activeCount, onClear, onClose, returnFocusRef, children }: FilterShellProps) {
  if (!dense) return <>{children}</>;
  return <QueueFilterSheet open={open} activeCount={activeCount} onClear={onClear} onClose={onClose} returnFocusRef={returnFocusRef}>{children}</QueueFilterSheet>;
}
