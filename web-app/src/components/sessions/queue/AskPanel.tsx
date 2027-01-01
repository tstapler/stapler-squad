"use client";
// +feature: review-queue

import { useState, type ReactNode } from "react";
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

/** Text longer than this may overflow three phone lines, so the More control is offered. */
const CLAMP_HINT_CHARS = 120;

/**
 * Ask panel for the queue detail. It paints from the row's data in the first frame and never waits on a
 * terminal, so it is correct whatever default tab the detail opened on.
 */
export function AskPanel({ item, nowMs = Date.now(), actions, terminalSlot, fill = false }: AskPanelProps) {
  const c = selectAskPanelContent(item, nowMs);
  // Keyed by session: stepping to another item folds the panel again instead of carrying the last item's choice.
  const [expandedFor, setExpandedFor] = useState<string | null>(null);
  const expanded = expandedFor === item.sessionId;
  const hasMore = c.details.length > 0 || c.text.length > CLAMP_HINT_CHARS;
  return (
    <section className={fill ? styles.panelFill : styles.panel} aria-label="Ask" data-testid="queue-ask-panel" data-kb-hide="" data-kind={c.kind} data-expanded={expanded}>
      <div className={styles.meta}>
        <span className={styles.chip}>{c.kindLabel}</span>
        {c.severity && <span data-testid="ask-severity">{c.severity.label}</span>}
        <span>{`${c.ageLabel} in queue`}</span>
      </div>
      <p className={styles.heading}>{c.heading}</p>
      {c.text ? (
        <p className={`${c.monospace ? styles.command : styles.text} ${expanded ? "" : styles.textClamped}`} data-testid="ask-text">{c.text}</p>
      ) : (
        <p className={styles.text} data-testid="ask-text">No details recorded. Open the terminal to see what the agent is doing.</p>
      )}
      {c.truncated && (
        <p className={styles.text} role="note" data-testid="ask-truncated">Cut off. Open the terminal to read the whole command before approving.</p>
      )}
      {c.details.length > 0 && (
        <dl className={`${styles.details} ${expanded ? "" : styles.detailsFolded}`}>
          {c.details.map((d) => (
            <div key={d.label} className={styles.detailRow}>
              <dt className={styles.detailLabel}>{d.label}</dt>
              <dd className={styles.detailValue}>{d.value}</dd>
            </div>
          ))}
        </dl>
      )}
      {hasMore && (
        <button type="button" className={styles.moreButton} aria-expanded={expanded} onClick={() => setExpandedFor(expanded ? null : item.sessionId)} data-testid="ask-more">{/* analytics-exempt */}
          {expanded ? "Less" : "More"}
        </button>
      )}
      {actions}
      {terminalSlot}
    </section>
  );
}
