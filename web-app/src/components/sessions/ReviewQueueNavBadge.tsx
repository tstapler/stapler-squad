"use client";

import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { attentionSummary, needsDecisionCount } from "@/components/sessions/queue/queueCounting";
import { NavBadge } from "@/components/ui/NavBadge";

interface ReviewQueueNavBadgeProps {
  inline?: boolean;
}

/**
 * Navigation badge that displays the count of items that need a decision. Alerts are
 * server-owned (docs/reference/review-queue-alerts.md); this component only displays.
 * Used in the header navigation to show queue status at a glance.
 */
export function ReviewQueueNavBadge({ inline = false }: ReviewQueueNavBadgeProps) {
  const { items } = useReviewQueueContext();

  // The strip's rule (queueCounting): informational items do not light the badge.
  const count = needsDecisionCount(items);

  // Always show badge (even when count is 0) for test visibility
  return (
    <NavBadge
      count={count}
      element="span"
      inline={inline}
      showWhenEmpty
      data-testid="review-queue-badge"
      aria-label={`Review queue: ${attentionSummary(items)}`}
      title={items.length === 0 ? "Review queue empty" : attentionSummary(items)}
    />
  );
}
