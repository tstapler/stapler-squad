"use client";

import { useState } from "react";
import "@/styles/touchRoot.css";
import { Context, EmptyState, EntryFooter, Questions, ResultList, ageLabel, waitingCount, type EntryProps } from "./EntryParts";
import { groupEntries } from "./model";
import { useNeedsYou } from "./useNeedsYou";
import type { NeedsYouProps } from "./NeedsYouCards";
import * as styles from "./needsYou.css";

/**
 * The dense-layout "Needs you" lane: entries on the left, the selected one beside it with its context.
 * On a phone the list and the entry are separate screens. It fills its parent, which must bound the
 * height to the visible viewport so the footer stays above the keyboard.
 */
export function NeedsYouSplit({ requests, actions, onAnswerMirrored, onOpenSession }: NeedsYouProps) {
  const state = useNeedsYou(actions);
  const entries = groupEntries(requests);
  const [selectedKey, setSelectedKey] = useState<string>();
  const [detail, setDetail] = useState(false);
  const index = Math.max(0, entries.findIndex((e) => e.key === selectedKey));
  const entry = entries[index];
  const props: EntryProps | undefined = entry && { entry, state, onAnswerMirrored, onOpenSession };
  const step = (by: number) => setSelectedKey(entries[index + by]?.key);

  if (!entry || !props) {
    return (
      <section className={styles.cards} aria-label="Needs you" data-testid="needs-you-split">
        <EmptyState />
      </section>
    );
  }
  return (
    <section className={styles.split} aria-label="Needs you" data-testid="needs-you-split" data-detail={detail} data-touch-root="">
      <div className={styles.list}>
        <h2 className={styles.heading}>Needs you · {entries.length}</h2>
        {entries.map((e) => {
          const left = waitingCount({ entry: e, state });
          return (
            <button
              key={e.key}
              type="button"
              className={styles.entryButton}
              aria-current={e.key === entry.key}
              data-testid={`needs-you-row-${e.key}`}
              onClick={() => {
                setSelectedKey(e.key);
                setDetail(true);
              }}
            >
              <span className={styles.entryText}>
                <strong>{e.title}</strong>
                <span className={styles.why}>
                  {e.who} · {ageLabel(e.createdAtSeconds)}
                </span>
              </span>
              <span className={styles.tag}>{left ? `${left} waiting` : "Answered"}</span>
              {/* analytics-exempt */}
            </button>
          );
        })}
      </div>
      <div className={styles.pane}>
        <header className={styles.paneHeader}>
          <button
            type="button" className={styles.back} aria-label="Back to list" data-testid="needs-you-back" onClick={() => setDetail(false)}>
            ‹
            {/* analytics-exempt */}
          </button>
          <h3 className={styles.paneTitle}>{entry.title}</h3>
          <button
            type="button" className={styles.button} aria-label="Previous item" disabled={index === 0} onClick={() => step(-1)}>
            ↑
            {/* analytics-exempt */}
          </button>
          <button
            type="button" className={styles.button} aria-label="Next item" disabled={index === entries.length - 1} onClick={() => step(1)}>
            ↓
            {/* analytics-exempt */}
          </button>
        </header>
        <div className={styles.paneScroll} key={entry.key}>
          <aside className={styles.aside} aria-label="Context">
            <Context entry={entry} />
          </aside>
          <div className={styles.paneQuestions}>
            <ResultList {...props} />
            <Questions {...props} />
          </div>
        </div>
        <EntryFooter entry={entry} state={state} className={styles.paneFooter} />
      </div>
    </section>
  );
}
