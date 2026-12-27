"use client";
// +feature: backlog:epic-badge

import * as styles from "./EpicBadge.css";

/** Marks an epic (an item decomposed into child items) in backlog lists. */
export function EpicBadge() {
  return (
    <span className={styles.badge} data-testid="epic-badge">
      Epic
    </span>
  );
}
