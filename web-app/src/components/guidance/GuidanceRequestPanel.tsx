"use client";
// +feature: guidance:request-panel

import { useState, useCallback } from "react";
import { Link } from "@/lib/nav";
import { askHref } from "@/lib/guidance/askHref";
import { useGuidanceAnswering } from "./useGuidanceAnswering";
import { GuidanceAnswerErrors } from "./GuidanceAnswerErrors";
import { useListGuidanceRequestsQuery } from "@/lib/api/guidanceApi";
import { COPY, DELIVERY_COPY } from "@/lib/copy/notificationCopy";
import { ActionButton } from "@/components/ui/notification-actions/ActionButton";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { deliveryView, snapshotOf, type DeliveryView } from "@/lib/guidance/deliveryView";
import { GuidanceDeliveryLine } from "./GuidanceDeliveryLine";
import { GuidanceQuestionForm, formatAnswers } from "./GuidanceQuestionForm";
import { LegacyAnswerForm } from "./LegacyAnswerForm";
import { isOwnerActionRequest, ownerActionQuestion } from "@/lib/guidance/ownerAction";
import * as styles from "./GuidanceRequestPanel.css";

export interface GuidanceRequestPanelProps {
  /** Matches session.v1.GuidanceRequest's scope string. */
  scope: "backlog-item" | "session";
  /** item_id or session_uuid, depending on scope. */
  scopeKey: string;
  /** Heading text; defaults to "Guidance requests". */
  title?: string;
  /** Takes the operator to the session's terminal; hook-mirrored questions can only be answered there. */
  onOpenSession?: () => void;
}


/**
 * GuidanceRequestPanel — the one shared component (AC3) rendering durable
 * guidance requests' pending/answered state. Embedded identically in
 * BacklogItemDetail, TriageReviewPanel, and SessionDetailView rather than
 * forked per view, per project_plans/durable-guidance-request's Phase 5 —
 * that duplication would also trip the jscpd/dupl duplication gates
 * (web-app/.jscpd.json, .golangci.yml).
 *
 * Renders nothing (no empty state) when the scope has no open/recent
 * requests, mirroring TriageReviewPanel's "nothing to show" convention.
 */
export function GuidanceRequestPanel({ scope, scopeKey, title = "Guidance requests", onOpenSession }: GuidanceRequestPanelProps) {
  const { data, error, isLoading } = useListGuidanceRequestsQuery(
    { scope, scopeKey },
    { skip: !scopeKey, pollingInterval: 5000 }
  );
  const { busyIds, errors, dismissError, submitAnswer } = useGuidanceAnswering();

  if (!scopeKey || isLoading || error) return null;
  const requests = data?.requests ?? [];
  if (requests.length === 0) return null;

  return (
    <section className={styles.panel} aria-live="polite" data-testid="guidance-request-panel">
      <h3 className={styles.heading}>{title}</h3>
      <GuidanceAnswerErrors errors={errors} onDismiss={dismissError} />
      <ul className={styles.list}>
        {requests.map((r) => (
          <GuidanceRequestItem
            key={r.id}
            request={r}
            busy={busyIds.has(r.id)}
            onSubmit={(answer, freeForm) => void submitAnswer(r, answer, freeForm)}
            onOpenSession={onOpenSession}
          />
        ))}
      </ul>
    </section>
  );
}

const EXPAND_THRESHOLD = 300; // chars; jsdom has no layout, so length (not scrollHeight) decides

/** Session-local expand state; resets on reload by design (not persisted). */
function useExpandable(text: string) {
  const [expanded, setExpanded] = useState(false);
  const toggle = useCallback(() => setExpanded((v) => !v), []);
  return { isLong: text.length > EXPAND_THRESHOLD, expanded, toggle };
}

function ExpandToggle({ expanded, onToggle, subject, testId }: { expanded: boolean; onToggle: () => void; subject: string; testId: string }) {
  return (
    // analytics-exempt
    <button
      type="button"
      className={styles.expandToggle}
      aria-expanded={expanded}
      aria-label={`${expanded ? "Show less" : "Show more"} ${subject} text`}
      data-testid={testId}
      onClick={onToggle}
    >
      {expanded ? "Show less" : "Show more"}
    </button>
  );
}

/** Clamped question text with its toggle; shared by the legacy and structured rows. */
function ExpandableQuestion({ text }: { text: string }) {
  const q = useExpandable(text);
  return (
    <div className={styles.questionWrapper}>
      <p className={q.expanded ? styles.questionExpanded : styles.questionClamped} data-testid="guidance-question-text" data-expanded={q.expanded}>
        {text}
      </p>
      {q.isLong && <ExpandToggle expanded={q.expanded} onToggle={q.toggle} subject="question" testId="guidance-question-toggle" />}
    </div>
  );
}

/** One single-question row. Also used by the Review Queue's "Needs you" group for mirrored questions. */
export function GuidanceRequestItem({
  request,
  busy,
  onSubmit,
  onOpenSession,
}: {
  request: PlainGuidanceRequest;
  busy: boolean;
  onSubmit: (answer: string, freeForm?: boolean) => void;
  onOpenSession?: () => void;
}) {
  const isPending = request.status === "pending";
  const ownerAction = isOwnerActionRequest(request);
  const questionStr = ownerActionQuestion(request);
  const answerStr = request.answer ?? "";
  const a = useExpandable(answerStr);
  if ((request.askVersion ?? 0) > 0) return <BatchedAskItem request={request} />;
  if ((request.questions?.length ?? 0) > 0) return <StructuredRequestItem request={request} busy={busy} onSubmit={onSubmit} onOpenSession={onOpenSession} />;
  return (
    <li
      className={`${styles.item} ${ownerAction && isPending ? styles.ownerActionItem : ""}`}
      data-testid={`guidance-request-${request.id}`}
    >
      <div className={styles.itemHeader}>
        <span
          className={isPending ? styles.badgePending : styles.badgeAnswered}
          data-testid="guidance-request-status"
        >
          {isPending ? (ownerAction ? "Waiting for your decision" : "Pending") : "Answered"}
        </span>
        <ExpandableQuestion text={questionStr} />
      </div>
      {isPending ? (
        <LegacyAnswerForm request={request} busy={busy} onSubmit={onSubmit} />
      ) : (
        <>
          <p className={a.expanded ? styles.answerExpanded : styles.answerClamped} data-testid="guidance-answer-text" data-expanded={a.expanded}>
            Answer: {answerStr}
          </p>
          {a.isLong && <ExpandToggle expanded={a.expanded} onToggle={a.toggle} subject="answer" testId="guidance-answer-toggle" />}
        </>
      )}
    </li>
  );
}


/** Strips what a hook row cannot do from the panel, including copy that promises a save (9) or a retry (5, 16). */
function paneOnlyView(view: DeliveryView, pending: boolean): DeliveryView | null {
  if (pending && view.row === 9) return null;
  const text = view.row === 5 ? DELIVERY_COPY.notSentPaneOnly : view.row === 16 ? DELIVERY_COPY.stillShowingPaneOnly : view.text;
  return { ...view, text, actions: view.actions.filter((a) => a === "open") };
}

/** A batched ask: listed here, answered only in the Review Queue (one submit for all its questions). */
function BatchedAskItem({ request }: { request: PlainGuidanceRequest }) {
  const pending = request.status === "pending";
  return (
    <li className={styles.item} data-testid={`guidance-request-${request.id}`}>
      <div className={styles.itemHeader}>
        <span className={pending ? styles.badgePending : styles.badgeAnswered} data-testid="guidance-request-status">
          {pending ? "Pending" : "Answered"}
        </span>
        <ExpandableQuestion text={request.ask?.title || request.questionText} />
      </div>
      <ol>
        {(request.ask?.questions ?? []).map((q) => (
          <li key={q.id}>{q.prompt}</li>
        ))}
      </ol>
      {pending ? (
        <Link href={askHref(request.id)} className={styles.ownerCardLink} data-testid={`guidance-ask-link-${request.id}`}>
          {COPY.answerInReviewQueue}
        </Link>
      ) : (
        <p data-testid="guidance-answer-text">Answer: {request.answer}</p>
      )}
    </li>
  );
}

/** A request that carries structured questions: the shared form, then its delivery-state line. */
function StructuredRequestItem({ request, busy, onSubmit, onOpenSession }: { request: PlainGuidanceRequest; busy: boolean; onSubmit: (answer: string) => void; onOpenSession?: () => void }) {
  const questions = (request.questions ?? []).map((q) => ({
    text: q.question,
    header: q.header || undefined,
    multiSelect: q.multiSelect,
    options: q.options.map((o) => ({ label: o.label, description: o.description || undefined })),
  }));
  const view = deliveryView(snapshotOf(request), { sending: busy });
  const pending = request.status === "pending";
  // AnswerGuidanceRequest only records and this panel runs no delivery action, so a hook row offers only "open".
  const hook = request.source === "ask_user_question_hook";
  const paneOnly = pending && hook;
  const openControl = hook && onOpenSession ? <ActionButton id="open-session" label={COPY.openSession} onClick={onOpenSession} /> : null;
  const shown = hook && view ? paneOnlyView(view, pending) : view;
  const line = shown && <GuidanceDeliveryLine view={shown} onAction={() => {}} openControl={openControl} />;
  // The read-only form drops its own control once a delivery line exists, so a line without "open" carries it.
  const delivery = paneOnly && shown && !shown.actions.includes("open") ? <>{line}{openControl}</> : line;
  return (
    <li className={styles.item} data-testid={`guidance-request-${request.id}`}>
      <div className={styles.itemHeader}>
        <span className={pending ? styles.badgePending : styles.badgeAnswered} data-testid="guidance-request-status">
          {pending ? "Pending" : "Answered"}
        </span>
        {!pending && <ExpandableQuestion text={request.questionText} />}
      </div>
      <GuidanceQuestionForm
        id={request.id}
        questions={questions}
        mode={pending && !paneOnly ? "answer" : "readonly"}
        canTypeText
        locked={busy || (view?.locked ?? false)}
        openControl={openControl}
        onSubmit={(answers) => onSubmit(formatAnswers(answers))}
        delivery={delivery}
      />
    </li>
  );
}
