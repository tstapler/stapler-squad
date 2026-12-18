"use client";

import { useRouter } from "@/lib/nav";
import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useReviewQueueNotifications } from "@/lib/hooks/useReviewQueueNotifications";
import { NotificationSound } from "@/lib/utils/notifications";
import { attentionSummary, needsDecisionCount } from "@/components/sessions/queue/queueCounting";
import { NavBadge } from "@/components/ui/NavBadge";

interface ReviewQueueNavBadgeProps {
  inline?: boolean;
}

/**
 * Navigation badge that displays the count of items in the review queue.
 * Used in the header navigation to show queue status at a glance.
 */
export function ReviewQueueNavBadge({ inline = false }: ReviewQueueNavBadgeProps) {
  const router = useRouter();
  const { items } = useReviewQueueContext();

  // Play notification sound when new items are added to the queue
  useReviewQueueNotifications(items, {
    enabled: true,
    soundType: NotificationSound.DING,
    showBrowserNotification: true,
    showToastNotification: true,
    notificationTitle: "Session Needs Attention",
    onNavigateToSession: (sessionId) => {
      // Navigate directly to review queue with session pre-selected
      router.push(`/review-queue?session=${sessionId}`);
    },
  });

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
