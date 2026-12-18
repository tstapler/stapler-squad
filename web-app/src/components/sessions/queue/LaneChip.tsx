"use client";
// +feature: review-queue

import * as styles from "./QueueChrome.css";

interface LaneChipProps {
  laneKey: string;
  label: string;
  count: number;
  pressed: boolean;
  panelId: string;
  onToggle: () => void;
}

/** One lane toggle; a 44 px target whose pressed state reveals the lane's list. */
export function LaneChip({ laneKey, label, count, pressed, panelId, onToggle }: LaneChipProps) {
  return (
    <button
      type="button"
      className={styles.touchButton}
      aria-expanded={pressed}
      aria-controls={panelId}
      onClick={onToggle}
      data-testid={`lane-chip-${laneKey}`}
    >{/* analytics-exempt */}
      {`${label} ${count}`}
    </button>
  );
}
