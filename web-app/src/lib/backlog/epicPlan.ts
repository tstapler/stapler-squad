import type { BacklogItem } from "@/lib/hooks/useBacklogService";

export const DEFAULT_EPIC_CONCURRENCY_CAP = 3;

export interface PlanLogEntry {
  version: number;
  reason: string;
  changed_children: string[];
  timestamp: string;
}

/** Decodes an epic's plan_log JSON; empty or malformed input yields an empty list. */
export function parsePlanLog(raw: string | undefined): PlanLogEntry[] {
  if (!raw) return [];
  try {
    const parsed: unknown = JSON.parse(raw);
    return Array.isArray(parsed) ? (parsed as PlanLogEntry[]) : [];
  } catch {
    return [];
  }
}

export function lastPlanLogEntry(raw: string | undefined): PlanLogEntry | undefined {
  const entries = parsePlanLog(raw);
  return entries[entries.length - 1];
}

/** How many of the epic's children are in progress, against its cap. */
export function concurrencyState(
  epic: Pick<BacklogItem, "epicConcurrencyCap">,
  children: Pick<BacklogItem, "status">[],
): { inFlight: number; cap: number } {
  return {
    inFlight: children.filter((c) => c.status === "in_progress").length,
    cap: epic.epicConcurrencyCap || DEFAULT_EPIC_CONCURRENCY_CAP,
  };
}

export const SUBTYPE_LABEL: Record<string, string> = {
  contract: "Contract",
  tracer_bullet: "Tracer bullet",
  slice: "Slice",
  integration: "Integration",
};
