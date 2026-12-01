import type { NotificationHistoryItem } from "@/lib/types/notification";

/**
 * What a notification's inline actions act on. The record outlives its target (the next approval of a
 * session reuses it), so anything held or settled for one target must not carry over to another.
 */
export function targetKeyOf(n: Pick<NotificationHistoryItem, "id" | "metadata" | "timestamp">): string {
  const md = n.metadata;
  const ids = [md?.["approval_id"], md?.["guidance_request_id"], md?.["item_id"]].map((v) => v ?? "");
  // A record that names no target would otherwise share one key with every later state of itself.
  const fallback = ids.every((v) => v === "") ? String(n.timestamp) : "";
  return [n.id, ...ids, fallback].join(":");
}
