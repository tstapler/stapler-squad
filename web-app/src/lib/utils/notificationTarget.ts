import type { NotificationHistoryItem } from "@/lib/types/notification";

/**
 * What a notification's inline actions act on. The record outlives its target (the next approval of a
 * session reuses it), so anything held or settled for one target must not carry over to another.
 */
export function targetKeyOf(n: Pick<NotificationHistoryItem, "id" | "metadata">): string {
  const md = n.metadata;
  const ids = [md?.["approval_id"], md?.["guidance_request_id"], md?.["item_id"]].map((v) => v ?? "");
  // Only the record id and its target ids: a timestamp would change while a held row keeps its old one.
  return [n.id, ...ids].join(":");
}
