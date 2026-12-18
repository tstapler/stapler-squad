# Review queue alerts

Who is alerted, for which transition, and what clears the alert. The server owns every
review-queue alert; the browser only displays server notifications.

## Rules

| Transition | Alert | Source |
|---|---|---|
| New item enters the queue with a decision-needing reason (input required, error, tests failing, task complete, uncommitted changes) | One notification | `OnItemAdded` |
| Item already queued changes to a different decision-needing reason (for example stale to input required) | One notification, id suffixed `-r-<reason>` | `OnItemUpdated` |
| Approval arrives on any item, queued or not | One approval notification (command preview, approval id) | approval handler, not the queue |
| Same reason updated again (new context, new activity time) | None | `noteAlertedReason` |
| Item is idle, stale or idle-timeout (the Informational tier) | None: no toast, no native notification, no Slack message, no unread record | `informationalReason` |

Alerts fire once per (item, reason) transition. A reason that returns after the item left the
queue is a new transition and alerts again.

## Clearing

- When an item leaves the queue, or drops to an informational reason, the unread alerts raised
  for it (`review-queue-<session>-<detectedMs>[-r-<reason>]`) are marked read
  (`retireItemNotifications`). Approval records clear through the approval decision path.
- The Alerts badge is the server's unread count. The browser creates no notification
  records of its own for queue items, so the count has no client duplicates.

## Unchanged

Delivery-gate suppression for hidden sessions, notification dedupe in the history store, and
the Slack queue-depth digest all apply to escalation alerts exactly as to entry alerts. The
`queue_item_created` webhook callback still fires only when an item enters the queue.

Code: `server/reviewqueue/review_queue_manager.go`; tests:
`server/reviewqueue/review_queue_alerts_test.go`.
