"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { QueueDensityMode } from "@/lib/features/reviewQueueFlags";
import * as styles from "./QueueModeFrame.css";

interface QueueModeFrameProps {
  density: QueueDensityMode;
  children: ReactNode;
}

/**
 * Scopes the dense layout's viewport variables (ADR-041) to the review-queue page. Legacy density gets a
 * box-less wrapper with no variables: the same element in both layouts, so a flag flip does not remount the page.
 */
export function QueueModeFrame({ density, children }: QueueModeFrameProps) {
  const dense = density === "dense";
  return (
    <div className={dense ? styles.frame : styles.passthrough} data-testid={dense ? "queue-mode-frame" : undefined}>
      {children}
    </div>
  );
}
