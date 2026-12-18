"use client";

import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { NavBadge } from "@/components/ui/NavBadge";

interface ReviewQueueNavBadgeProps {
  inline?: boolean;
}

/**
 * Navigation badge that displays the count of items in the review queue. Alerts are
 * server-owned (docs/reference/review-queue-alerts.md); this component only displays.
 * Used in the header navigation to show queue status at a glance.
 */
export function ReviewQueueNavBadge({ inline = false }: ReviewQueueNavBadgeProps) {
  const { items } = useReviewQueueContext();

  const count = items.length;

  // Always show badge (even when count is 0) for test visibility
  return (
    <NavBadge
      count={count}
      element="span"
      inline={inline}
      showWhenEmpty
      data-testid="review-queue-badge"
      aria-label={`${count} item${count !== 1 ? "s" : ""} in review queue`}
      title={`${count} session${count !== 1 ? "s" : ""} ${count > 0 ? "need attention" : "- queue empty"}`}
    />
  );
}
