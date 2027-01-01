"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { QueueDensityMode } from "@/lib/features/reviewQueueFlags";
import "@/styles/touchRoot.css";
import * as styles from "./QueueModeFrame.css";

interface QueueModeFrameProps {
  density: QueueDensityMode;
  children: ReactNode;
}

/**
 * Scopes the dense layout's viewport variables (ADR-041) to the review-queue page. Legacy density renders
 * the children untouched, so flag-off markup and computed styles are unchanged.
 */
export function QueueModeFrame({ density, children }: QueueModeFrameProps) {
  if (density !== "dense") return <>{children}</>;
  return (
    <div className={styles.frame} data-testid="queue-mode-frame" data-touch-root="">
      {children}
    </div>
  );
}
