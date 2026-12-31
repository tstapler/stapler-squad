"use client";

import { Fragment } from "react";
import { Link } from "@/lib/nav";
import { GuidanceAnswerErrors } from "@/components/guidance/GuidanceAnswerErrors";
import { GuidanceRequestItem } from "@/components/guidance/GuidanceRequestPanel";
import type { GuidanceAnswering } from "@/components/guidance/useGuidanceAnswering";
import { AskContextView } from "./AskContextView";
import { QuestionField } from "./QuestionField";
import {
  isAskRow,
  isMirroredRow,
  pendingQuestions,
  planSubmit,
  safeRecommended,
  storedResults,
  unsentQuestions,
  type Entry,
  type Result,
} from "./model";
import type { NeedsYou } from "./useNeedsYou";
import * as styles from "./needsYou.css";

export interface EntryProps {
  entry: Entry;
  state: NeedsYou;
  /** Send for a mirrored or structured row, which keeps its own button. */
  onAnswerMirrored: (id: string, answer: string) => void;
  /** Per-row state of those sends, as useGuidanceAnswering returns it. */
  mirroredSends?: Pick<GuidanceAnswering, "busyIds" | "errors" | "dismissError">;
  onOpenSession?: (sessionUuid: string) => void;
}

/** What the server stores beats a "Not sent"; one whose question has closed is unknown. */
const allResults = (entry: Entry, state: NeedsYou): Result[] => {
  const stored = entry.rows.flatMap(storedResults);
  const open = new Set(pendingQuestions(entry).map((q) => q.key));
  const sent = state
    .results(entry)
    .filter((r) => r.label !== "Not sent" || !stored.some((s) => s.key === r.key))
    .map((r): Result =>
      r.label === "Not sent" && !open.has(r.key)
        ? { ...r, tone: "warn", label: "Unconfirmed", detail: "No longer open. Your answer may not have arrived." }
        : r,
    );
  return [...stored.filter((r) => !sent.some((s) => s.key === r.key)), ...sent];
};

export const openQuestions = ({ entry, state }: Pick<EntryProps, "entry" | "state">) => unsentQuestions(entry, state.results(entry));

/** Ask rows that still have a question to show. */
function openAsks(props: Pick<EntryProps, "entry" | "state">) {
  const rowIds = new Set(openQuestions(props).map((q) => q.rowId));
  return props.entry.rows.filter(isAskRow).filter((r) => rowIds.has(r.id));
}

/** Answered rows stay for their delivery line. */
const mirrored = (entry: Entry) => entry.rows.filter((r) => isMirroredRow(r) && (r.status === "pending" || r.status === "answered"));

export const waitingCount = (props: Pick<EntryProps, "entry" | "state">): number =>
  openQuestions(props).length + mirrored(props.entry).filter((r) => r.status === "pending").length;

export function statusTag(props: Pick<EntryProps, "entry" | "state">): string {
  const left = waitingCount(props);
  if (left) return `${left} waiting`;
  return allResults(props.entry, props.state).some((r) => r.label === "Unconfirmed") ? "Unconfirmed" : "Answered";
}

/** Submit is possible: something is chosen, nothing is invalid and nothing is in flight. */
function submitPlan({ entry, state }: Pick<EntryProps, "entry" | "state">) {
  const questions = openQuestions({ entry, state });
  const plan = planSubmit(questions, state.draftOf);
  const busy = state.busy(entry);
  return { questions, plan, busy, blocked: busy || plan.answered === 0 || !!plan.error };
}

export function ResultList({ entry, state }: Pick<EntryProps, "entry" | "state">) {
  const results = allResults(entry, state);
  // The live region stays mounted so that the first result is announced.
  return (
    <div role="status" className={styles.live}>
      {results.length > 0 && (
        <ul className={styles.results} aria-label="What your answers did">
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
      )}
    </div>
  );
}

/** The context of the only open ask; with several, Questions puts each beside its own questions. */
export function Context(props: Pick<EntryProps, "entry" | "state">) {
  const [first, ...more] = openAsks(props);
  const context = more.length === 0 ? first?.ask.context : undefined;
  return context ? <AskContextView context={context} /> : null;
}

export function MirroredErrors({ sends }: { sends: EntryProps["mirroredSends"] }) {
  return sends ? <GuidanceAnswerErrors errors={sends.errors} onDismiss={sends.dismissError} /> : null;
}

export function Questions({ entry, state, onAnswerMirrored, mirroredSends, onOpenSession }: EntryProps) {
  const { questions, busy, blocked } = submitPlan({ entry, state });
  const send = () => void (!blocked && state.submit(entry));
  const opener = (uuid: string | undefined) => (uuid && onOpenSession ? () => onOpenSession(uuid) : undefined);
  const asks = openAsks({ entry, state });
  return (
    <>
      {entry.itemId && (
        <Link href={`/backlog?item=${entry.itemId}`} className={styles.link}>
          Open backlog item
        </Link>
      )}
      {questions.map((q, i) => {
        const startsAsk = asks.length > 1 && questions[i - 1]?.rowId !== q.rowId;
        const ask = startsAsk ? asks.find((r) => r.id === q.rowId)?.ask : undefined;
        return (
          <Fragment key={q.key}>
            {ask && <h4 className={styles.prompt}>{ask.title}</h4>}
            {ask?.context && <AskContextView context={ask.context} />}
            <QuestionField q={q} draft={state.draftOf(q)} disabled={busy} onChange={(d) => state.setDraft(q, d)} onSend={send} />
          </Fragment>
        );
      })}
      {mirrored(entry).length > 0 && (
        <ul className={styles.mirrored}>
          {mirrored(entry).map((r) => (
            <GuidanceRequestItem
              key={r.id}
              request={r}
              busy={mirroredSends?.busyIds.has(r.id) ?? false}
              onSubmit={(answer) => onAnswerMirrored(r.id, answer)}
              onOpenSession={opener(r.sessionUuid || r.askerSessionUuid)}
            />
          ))}
        </ul>
      )}
    </>
  );
}

/** One Submit per entry, above it a line saying what it will do. Renders nothing when no question is left. */
export function EntryFooter({ entry, state, className }: Pick<EntryProps, "entry" | "state"> & { className: string }) {
  const { questions, plan, busy, blocked } = submitPlan({ entry, state });
  if (questions.length === 0) return null;
  return (
    <div className={className} data-testid={`ask-footer-${entry.key}`}>
      <p className={styles.plan} aria-live="polite" data-testid="ask-plan">
        {plan.error || plan.summary}
      </p>
      <div className={styles.footerRow}>
        {questions.some((q) => safeRecommended(q).length > 0) && (
          <button
            type="button" className={styles.button} data-testid="ask-accept-all" disabled={busy} onClick={() => state.acceptRecommended(entry)}>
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
