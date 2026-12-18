"use client";
// +feature: review-queue

import type { ReactNode } from "react";
import type { ReviewItem } from "@/gen/session/v1/types_pb";
import { selectAskPanelContent } from "./askPanelContent";
import * as styles from "./AskPanel.css";

interface AskPanelProps {
  item: ReviewItem;
  /** Injected for tests; defaults to the wall clock. */
  nowMs?: number;
  /** In-place decision buttons; omitted when the phone tray owns them. */
  actions?: ReactNode;
  /** Terminal state strip and Open terminal control, rendered under the ask. */
  terminalSlot?: ReactNode;
  /** Grow to fill the detail while the terminal region has nothing to show (ask-first, terminal not opened). */
  fill?: boolean;
}

/**
 * Ask panel for the queue detail. It paints from the row's data in the first frame and never waits on a
 * terminal, so it is correct whatever default tab the detail opened on.
 */
export function AskPanel({ item, nowMs = Date.now(), actions, terminalSlot, fill = false }: AskPanelProps) {
  const c = selectAskPanelContent(item, nowMs);
  return (
    <section className={fill ? styles.panelFill : styles.panel} aria-label="Ask" data-testid="queue-ask-panel" data-kind={c.kind}>
      <div className={styles.meta}>
        <span className={styles.chip}>{c.kindLabel}</span>
        {c.severity && <span data-testid="ask-severity">{c.severity.label}</span>}
        <span>{`${c.ageLabel} in queue`}</span>
      </div>
      <p className={styles.heading}>{c.heading}</p>
      {c.text ? (
        <p className={c.monospace ? styles.command : styles.text} data-testid="ask-text">{c.text}</p>
      ) : (
        <p className={styles.text} data-testid="ask-text">No details recorded. Open the terminal to see what the agent is doing.</p>
      )}
      {c.truncated && (
        <p className={styles.text} role="note" data-testid="ask-truncated">Cut off. Open the terminal to read the whole command before approving.</p>
      )}
      {c.details.length > 0 && (
        <dl className={styles.details}>
          {c.details.map((d) => (
            <div key={d.label} className={styles.detailRow}>
              <dt className={styles.detailLabel}>{d.label}</dt>
              <dd className={styles.detailValue}>{d.value}</dd>
            </div>
          ))}
        </dl>
      )}
      {actions}
      {terminalSlot}
    </section>
  );
}
