"use client";

import { useState } from "react";
import "@/styles/touchRoot.css";
import { Context, EmptyState, EntryFooter, MirroredErrors, Questions, ResultList, ageLabel, waitingCount, type EntryProps } from "./EntryParts";
import { useNeedsYou } from "./useNeedsYou";
import type { NeedsYouProps } from "./NeedsYouCards";
import * as styles from "./needsYou.css";

/**
 * The dense-layout "Needs you" lane: entries on the left, the selected one beside it with its context.
 * On a phone the list and the entry are separate screens. It fills its parent, which must bound the
 * height to the visible viewport so the footer stays above the keyboard.
 */
export function NeedsYouSplit({ requests, actions, onAnswerMirrored, mirroredSends, onOpenSession }: NeedsYouProps) {
  const state = useNeedsYou(actions, requests);
  const { entries } = state;
  const [selected, setSelected] = useState<{ key?: string; index: number }>({ index: 0 });
  const [detail, setDetail] = useState(false);
  const found = entries.findIndex((e) => e.key === selected.key);
  // Pinned by key; a removed entry gives way to its neighbour, and a phone goes back to the list.
  const index = found >= 0 ? found : Math.max(0, Math.min(selected.index, entries.length - 1));
  const entry = entries[index];
  if (entry && (entry.key !== selected.key || index !== selected.index)) {
    if (found < 0 && selected.key) setDetail(false);
    setSelected({ key: entry.key, index });
  }
  const props: EntryProps | undefined = entry && { entry, state, onAnswerMirrored, mirroredSends, onOpenSession };
  const select = (at: number) => setSelected({ key: entries[at]?.key, index: at });

  if (!entry || !props) {
    return (
      <section className={styles.cards} aria-label="Needs you" data-testid="needs-you-split">
        <MirroredErrors sends={mirroredSends} />
        <EmptyState />
      </section>
    );
  }
  return (
    <section className={styles.split} aria-label="Needs you" data-testid="needs-you-split" data-detail={detail} data-touch-root="">
      <div className={styles.list}>
        <h2 className={styles.heading}>Needs you · {entries.length}</h2>
        {entries.map((e, i) => {
          const left = waitingCount({ entry: e, state });
          return (
            <button
              key={e.key}
              type="button"
              className={styles.entryButton}
              aria-current={e.key === entry.key}
              data-testid={`needs-you-row-${e.key}`}
              onClick={() => {
                select(i);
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
            type="button" className={styles.button} aria-label="Previous item" disabled={index === 0} onClick={() => select(index - 1)}>
            ↑
            {/* analytics-exempt */}
          </button>
          <button
            type="button" className={styles.button} aria-label="Next item" disabled={index === entries.length - 1} onClick={() => select(index + 1)}>
            ↓
            {/* analytics-exempt */}
          </button>
        </header>
        <MirroredErrors sends={mirroredSends} />
        <div className={styles.paneScroll} key={entry.key}>
          <aside className={styles.aside} aria-label="Context">
            <Context {...props} />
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
