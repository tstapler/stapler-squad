"use client";
// +feature: review-queue

import * as styles from "./QueueChrome.css";

interface LaneChipProps {
  laneKey: string;
  label: string;
  count: number;
  pressed: boolean;
  onToggle: () => void;
}

/** One lane toggle; a 44 px target whose pressed state reveals the lane's list. */
export function LaneChip({ laneKey, label, count, pressed, onToggle }: LaneChipProps) {
  return (
    <button
      type="button"
      className={styles.touchButton}
      aria-pressed={pressed}
      onClick={onToggle}
      data-testid={`lane-chip-${laneKey}`}
    >{/* analytics-exempt */}
      {`${label} ${count}`}
    </button>
  );
}
