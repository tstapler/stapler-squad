"use client";
// +feature: review-queue

import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { useQueueTraySlot } from "@/lib/utils/queueTraySlot";
import { QueueDecisionActions, type QueueDecisionApi } from "./QueueDecisionActions";
import { itemPositionLabel } from "./queueCounting";
import { usePublishTrayHeight } from "./QueueListTray";
import * as styles from "./QueueActionTray.css";

interface QueueActionTrayProps {
  item: Pick<ReviewItem, "sessionId" | "metadata">;
  api: QueueDecisionApi;
  position: number;
  total: number;
  nextTitle?: string;
  onPrevious: () => void;
  onNext: () => void;
}

/**
 * Phone action tray (R1 V2, R3): stepper row above the actions, in the thumb zone. Pinned to the bottom of the
 * detail with the bottom-nav height and safe area reserved. The stepper is always buttons; swipe is not built.
 */
export function QueueActionTray({ item, api, position, total, nextTitle, onPrevious, onNext }: QueueActionTrayProps) {
  const slotNode = useQueueTraySlot();
  const trayRef = usePublishTrayHeight(); // the toast dock reads --queue-tray-height so it sits above the tray, never over the terminal keys
  return (
    <div ref={trayRef} className={styles.tray} data-testid="queue-action-tray" data-kb-hide="">
      {/* The phone toast deck renders here, between the terminal soft keys and the controls below. */}
      <div data-testid="queue-tray-toast-slot" style={slotNode ? { marginBottom: 8 } : undefined}>{slotNode}</div>
      <div className={styles.trayBody}>
      <div className={styles.stepper}>
        <button type="button" className={styles.step} onClick={onPrevious} aria-label="Previous item" data-testid="queue-tray-prev">{/* analytics-exempt */}‹</button>
        <span className={styles.stepLabel}>
          {position > 0 && total > 0 ? itemPositionLabel(position, total) : ""}
          {nextTitle ? ` · Next: ${nextTitle}` : ""}
        </span>
        <button type="button" className={styles.step} onClick={onNext} aria-label="Next item" data-testid="queue-tray-next">{/* analytics-exempt */}›</button>
      </div>
      <QueueDecisionActions item={item} api={api} />
      </div>
    </div>
  );
}
