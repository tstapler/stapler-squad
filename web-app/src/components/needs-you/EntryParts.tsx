"use client";

import { GuidanceRequestItem } from "@/components/guidance/GuidanceRequestPanel";
import { AskContextView } from "./AskContextView";
import { QuestionField } from "./QuestionField";
import { isAskRow, isMirroredRow, pendingQuestions, planSubmit, safeRecommended, storedResults, type Entry, type Result } from "./model";
import type { NeedsYou } from "./useNeedsYou";
import * as styles from "./needsYou.css";

export interface EntryProps {
  entry: Entry;
  state: NeedsYou;
  /** Send for a mirrored or structured row, which keeps its own button. */
  onAnswerMirrored: (id: string, answer: string) => void;
  onOpenSession?: (sessionUuid: string) => void;
}

const allResults = (entry: Entry, state: NeedsYou): Result[] => {
  const sent = state.results(entry);
  const stored = entry.rows.flatMap(storedResults).filter((r) => !sent.some((s) => s.key === r.key));
  return [...stored, ...sent];
};

/** Questions still to show: waiting rows, minus those this tab has just sent. */
export function openQuestions({ entry, state }: Pick<EntryProps, "entry" | "state">) {
  const done = new Set(
    state
      .results(entry)
      .filter((r) => r.label !== "Not sent")
      .map((r) => r.key),
  );
  return pendingQuestions(entry).filter((q) => !done.has(q.key));
}

const mirrored = (entry: Entry) => entry.rows.filter((r) => isMirroredRow(r) && r.status === "pending");

export const waitingCount = (props: Pick<EntryProps, "entry" | "state">): number => openQuestions(props).length + mirrored(props.entry).length;

export function ResultList({ entry, state }: Pick<EntryProps, "entry" | "state">) {
  const results = allResults(entry, state);
  if (results.length === 0) return null;
  return (
    <ul className={styles.results} aria-label="What your answers did" role="status">
      {results.map((r) => (
        <li key={r.key} className={styles.result} data-testid={`ask-result-${r.key}`}>
          <span className={styles.tone[r.tone]}>{r.label}</span>
          <span className={styles.resultText}>
            <strong>{r.prompt}</strong>
            <span className={styles.why}>{r.detail}</span>
          </span>
        </li>
      ))}
    </ul>
  );
}

export function Context({ entry }: { entry: Entry }) {
  const context = entry.rows.find(isAskRow)?.ask?.context;
  return context ? <AskContextView context={context} /> : null;
}

export function Questions({ entry, state, onAnswerMirrored, onOpenSession }: EntryProps) {
  const busy = state.busy(entry);
  const { sessionUuid } = entry;
  const open = sessionUuid && onOpenSession ? () => onOpenSession(sessionUuid) : undefined;
  return (
    <>
      {openQuestions({ entry, state }).map((q) => (
        <QuestionField key={q.key} q={q} draft={state.draftOf(q)} disabled={busy} onChange={(d) => state.setDraft(q, d)} />
      ))}
      {mirrored(entry).length > 0 && (
        <ul className={styles.mirrored}>
          {mirrored(entry).map((r) => (
            <GuidanceRequestItem key={r.id} request={r} busy={busy} onSubmit={(answer) => onAnswerMirrored(r.id, answer)} onOpenSession={open} />
          ))}
        </ul>
      )}
    </>
  );
}

/** One Submit per entry, above it a line saying what it will do. Renders nothing when no question is left. */
export function EntryFooter({ entry, state, className }: Pick<EntryProps, "entry" | "state"> & { className: string }) {
  const questions = openQuestions({ entry, state });
  if (questions.length === 0) return null;
  const plan = planSubmit(questions, state.draftOf);
  const busy = state.busy(entry);
  const blocked = busy || plan.answered === 0 || !!plan.error;
  return (
    <div className={className} data-testid={`ask-footer-${entry.key}`}>
      <p className={styles.plan} aria-live="polite" data-testid="ask-plan">
        {plan.error || plan.summary}
      </p>
      <div className={styles.footerRow}>
        {questions.some((q) => safeRecommended(q).length > 0) && (
          <button
            type="button" className={styles.button} data-testid="ask-accept-all" onClick={() => state.acceptRecommended(entry)}>
            Accept all recommended
            {/* analytics-exempt */}
          </button>
        )}
        <button
          type="button"
          className={styles.primary}
          data-testid="ask-submit"
          aria-disabled={blocked || undefined}
          onClick={() => !blocked && void state.submit(entry)}
        >
          {busy ? "Sending…" : `Submit ${plan.answered} of ${plan.total}`}
          {/* analytics-exempt */}
        </button>
      </div>
    </div>
  );
}

export const EmptyState = () => (
  <p className={styles.empty} data-testid="needs-you-empty">
    Nothing needs you.
  </p>
);

export function ageLabel(createdAtSeconds: number, nowMs = Date.now()): string {
  if (!createdAtSeconds) return "";
  const min = Math.max(0, Math.round((nowMs / 1000 - createdAtSeconds) / 60));
  if (min < 60) return `${min}m`;
  return min < 60 * 24 ? `${Math.round(min / 60)}h` : `${Math.round(min / 1440)}d`;
}
