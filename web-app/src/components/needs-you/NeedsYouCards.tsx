"use client";

import { useEffect, useRef, useState } from "react";
import "@/styles/touchRoot.css";
import { Context, EmptyState, EntryFooter, MirroredErrors, Questions, ResultList, ageLabel, statusTag, waitingCount, type EntryProps } from "./EntryParts";
import { useNeedsYou, type AnswerActions } from "./useNeedsYou";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { entryOfRow } from "./model";
import * as styles from "./needsYou.css";

export interface NeedsYouProps {
  requests: PlainGuidanceRequest[];
  actions: AnswerActions;
  onAnswerMirrored: (id: string, answer: string) => void;
  mirroredSends?: EntryProps["mirroredSends"];
  onOpenSession?: (sessionUuid: string) => void;
  /** The row a deep link or step names; each new object opens its entry again. */
  focus?: { rowId?: string };
}

/** The legacy-layout "Needs you" group: one card per entry, one open at a time. */
export function NeedsYouCards({ requests, actions, onAnswerMirrored, mirroredSends, onOpenSession, focus }: NeedsYouProps) {
  const state = useNeedsYou(actions, requests);
  const { entries } = state;
  const [openKey, setOpenKey] = useState<string | null>();
  const [focused, setFocused] = useState<NeedsYouProps["focus"]>();
  const target = focus !== focused ? entryOfRow(entries, focus?.rowId) : undefined;
  if (target) {
    setFocused(focus);
    setOpenKey(target.key);
  } else if (openKey === undefined && entries[0]) {
    // Pin the default by key, so a refetch cannot swap the open card mid-typing.
    setOpenKey(entries[0].key);
  }
  const openRef = useRef<HTMLElement>(null);
  useEffect(() => {
    if (focused) openRef.current?.scrollIntoView?.({ block: "nearest" });
  }, [focused]);

  return (
    <section className={styles.cards} aria-label="Needs you" data-testid="needs-you-cards" data-touch-root="">
      <h2 className={styles.heading}>Needs you</h2>
      <MirroredErrors sends={mirroredSends} />
      {entries.every((entry) => waitingCount({ entry, state }) === 0) && <EmptyState />}
      {entries.map((entry) => {
        const open = entry.key === openKey;
        const props: EntryProps = { entry, state, onAnswerMirrored, mirroredSends, onOpenSession };
        return (
          <article key={entry.key} ref={open ? openRef : undefined} className={styles.card} data-testid={`needs-you-card-${entry.key}`}>
            <button
              type="button" className={styles.entryButton} aria-expanded={open} onClick={() => setOpenKey(open ? null : entry.key)}>
              <span className={styles.entryText}>
                <strong>{entry.title}</strong>
                <span className={styles.why}>
                  {entry.who} · {ageLabel(entry.createdAtSeconds)}
                </span>
              </span>
              <span className={styles.tag}>{statusTag(props)}</span>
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
