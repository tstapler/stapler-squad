import type { NotificationHistoryItem } from "@/lib/types/notification";

/**
 * What a notification's inline actions act on. The record outlives its target (the next approval of a
 * session reuses it), so anything held or settled for one target must not carry over to another.
 */
export function targetKeyOf(n: Pick<NotificationHistoryItem, "id" | "metadata">): string {
  const md = n.metadata;
  return `${n.id}:${md?.["approval_id"] ?? ""}:${md?.["guidance_request_id"] ?? ""}:${md?.["item_id"] ?? ""}`;
}
