"use client";
// +feature: guidance:request-panel

import { useState, useCallback } from "react";
import { useListGuidanceRequestsQuery, useAnswerGuidanceRequestMutation } from "@/lib/api/guidanceApi";
import { getErrorMessage } from "@/lib/utils/connectError";
import { COPY } from "@/lib/copy/notificationCopy";
import { ActionButton } from "@/components/ui/notification-actions/ActionButton";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { deliveryView, snapshotOf } from "@/lib/guidance/deliveryView";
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


/** Encapsulates the answer-submission mutation + in-flight/error state, split out to keep GuidanceRequestPanel short. */
function useGuidanceAnswering() {
  const [answerGuidanceRequest] = useAnswerGuidanceRequestMutation();
  const [answeringId, setAnsweringId] = useState<string | null>(null);
  const [answerError, setAnswerError] = useState<string | null>(null);

  const submitAnswer = useCallback(
    async (id: string, answer: string) => {
      setAnsweringId(id);
      setAnswerError(null);
      try {
        const result = await answerGuidanceRequest({ id, answer }).unwrap();
        if (!result.applied) {
          setAnswerError("This question was already answered by someone else.");
        } else if (result.notAppliedReason) {
          setAnswerError(`Not applied: ${result.notAppliedReason}`);
        }
      } catch (err) {
        setAnswerError(
          getErrorMessage(err, "Failed to submit answer. It may no longer be pending — reload and try again.")
        );
      } finally {
        setAnsweringId(null);
      }
    },
    [answerGuidanceRequest]
  );

  return { answeringId, answerError, submitAnswer };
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
  const { answeringId, answerError, submitAnswer } = useGuidanceAnswering();

  if (!scopeKey || isLoading || error) return null;
  const requests = data?.requests ?? [];
  if (requests.length === 0) return null;

  return (
    <section className={styles.panel} aria-live="polite" data-testid="guidance-request-panel">
      <h3 className={styles.heading}>{title}</h3>
      {answerError && (
        <p className={styles.errorText} role="alert">
          {answerError}
        </p>
      )}
      <ul className={styles.list}>
        {requests.map((r) => (
          <GuidanceRequestItem
            key={r.id}
            request={r}
            busy={answeringId === r.id}
            onSubmit={(answer) => void submitAnswer(r.id, answer)}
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

function GuidanceRequestItem({
  request,
  busy,
  onSubmit,
  onOpenSession,
}: {
  request: PlainGuidanceRequest;
  busy: boolean;
  onSubmit: (answer: string) => void;
  onOpenSession?: () => void;
}) {
  const isPending = request.status === "pending";
  const ownerAction = isOwnerActionRequest(request);
  const questionStr = ownerActionQuestion(request);
  const answerStr = request.answer ?? "";
  const a = useExpandable(answerStr);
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
  // AnswerGuidanceRequest only records; a hook-mirrored dialog is answered in the pane.
  const paneOnly = pending && request.source === "ask_user_question_hook";
  const openControl = paneOnly && onOpenSession ? <ActionButton id="open-session" label={COPY.openSession} onClick={onOpenSession} /> : null;
  const line = view && <GuidanceDeliveryLine view={view} onAction={() => {}} openControl={openControl} />;
  // The read-only form drops its own control once a delivery line exists, so a line without "open" carries it.
  const delivery = paneOnly && line && !view.actions.includes("open") ? <>{line}{openControl}</> : line;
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
