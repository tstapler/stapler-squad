"use client";

import { useState } from "react";
import "@/styles/touchRoot.css";
import { Context, EmptyState, EntryFooter, MirroredErrors, Questions, ResultList, ageLabel, waitingCount, type EntryProps } from "./EntryParts";
import { useNeedsYou, type AnswerActions } from "./useNeedsYou";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import * as styles from "./needsYou.css";

export interface NeedsYouProps {
  requests: PlainGuidanceRequest[];
  actions: AnswerActions;
  onAnswerMirrored: (id: string, answer: string) => void;
  mirroredSends?: EntryProps["mirroredSends"];
  onOpenSession?: (sessionUuid: string) => void;
}

/** The legacy-layout "Needs you" group: one card per entry, one open at a time. */
export function NeedsYouCards({ requests, actions, onAnswerMirrored, mirroredSends, onOpenSession }: NeedsYouProps) {
  const state = useNeedsYou(actions, requests);
  const { entries } = state;
  const [openKey, setOpenKey] = useState<string | null>();
  // Pin the default by key, so a refetch cannot swap the open card mid-typing.
  if (openKey === undefined && entries[0]) setOpenKey(entries[0].key);

  return (
    <section className={styles.cards} aria-label="Needs you" data-testid="needs-you-cards" data-touch-root="">
      <h2 className={styles.heading}>Needs you</h2>
      <MirroredErrors sends={mirroredSends} />
      {entries.length === 0 && <EmptyState />}
      {entries.map((entry) => {
        const open = entry.key === openKey;
        const props: EntryProps = { entry, state, onAnswerMirrored, mirroredSends, onOpenSession };
        const left = waitingCount(props);
        return (
          <article key={entry.key} className={styles.card} data-testid={`needs-you-card-${entry.key}`}>
            <button
              type="button" className={styles.entryButton} aria-expanded={open} onClick={() => setOpenKey(open ? null : entry.key)}>
              <span className={styles.entryText}>
                <strong>{entry.title}</strong>
                <span className={styles.why}>
                  {entry.who} · {ageLabel(entry.createdAtSeconds)}
                </span>
              </span>
              <span className={styles.tag}>{left ? `${left} waiting` : "Answered"}</span>
              {/* analytics-exempt */}
            </button>
            {open && (
              <>
                <div className={styles.cardBody}>
                  <ResultList {...props} />
                  <Context {...props} />
                  <Questions {...props} />
                </div>
                <EntryFooter entry={entry} state={state} className={styles.cardFooter} />
              </>
            )}
          </article>
        );
      })}
    </section>
  );
}
