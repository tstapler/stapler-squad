"use client";

import { useState } from "react";
import { isWaiverRequest } from "@/lib/guidance/ownerAction";
import * as styles from "./GuidanceRequestPanel.css";

/** The yes/no, multiple-choice and short-answer forms of a request that carries no structured questions. */
export interface LegacyRequest {
  id: string;
  questionText: string;
  questionType: string;
  options: string[];
  /** Empty on a reviewer escalation: no session is waiting to read typed text. */
  askerSessionUuid?: string;
}

interface AnswerFormProps {
  request: LegacyRequest;
  busy: boolean;
  /** freeForm is true for typed text, which on a waiver request never waives anything. */
  onSubmit: (answer: string, freeForm?: boolean) => void;
  /** Controlled typed text, so a caller can keep it while the form is unmounted. */
  draft?: string;
  onDraftChange?: (value: string) => void;
}

export function LegacyAnswerForm(props: AnswerFormProps) {
  switch (props.request.questionType) {
    case "yes-no":
      return <WithFreeForm {...props}><YesNoAnswer {...props} /></WithFreeForm>;
    case "multiple-choice":
      return <WithFreeForm {...props}><MultipleChoiceAnswer {...props} /></WithFreeForm>;
    default:
      return <ShortAnswerForm {...props} />;
  }
}

/** Choice questions still accept a typed answer: the agent's options are suggestions, not the only valid replies. */
function WithFreeForm({ children, ...props }: AnswerFormProps & { children: React.ReactNode }) {
  return (
    <>
      {children}
      <ShortAnswerForm {...props} />
    </>
  );
}

function YesNoAnswer({ request, busy, onSubmit }: AnswerFormProps) {
  return (
    <div className={styles.actions}>
      <button
        type="button"
        className={styles.answerButton}
        disabled={busy}
        onClick={() => onSubmit("yes")}
        data-testid={`guidance-answer-yes-${request.id}`}
      >
        {/* analytics-exempt */}
        Yes
      </button>
      <button
        type="button"
        className={styles.answerButton}
        disabled={busy}
        onClick={() => onSubmit("no")}
        data-testid={`guidance-answer-no-${request.id}`}
      >
        {/* analytics-exempt */}
        No
      </button>
    </div>
  );
}

function MultipleChoiceAnswer({ request, busy, onSubmit }: AnswerFormProps) {
  return (
    <div className={styles.actions}>
      {request.options.map((opt) => (
        <button
          key={opt}
          type="button"
          className={styles.answerButton}
          disabled={busy}
          onClick={() => onSubmit(opt)}
          data-testid={`guidance-answer-option-${request.id}-${opt}`}
        >
          {/* analytics-exempt */}
          {opt}
        </button>
      ))}
    </div>
  );
}

function ShortAnswerForm({ request, busy, onSubmit, draft, onDraftChange }: AnswerFormProps) {
  const [localValue, setLocalValue] = useState("");
  const value = draft ?? localValue;
  const setValue = onDraftChange ?? setLocalValue;
  return (
    <>
    {isWaiverRequest(request.questionText) && (
      <p className={styles.waiverHint} id={`waiver-hint-${request.id}`} data-testid={`guidance-waiver-hint-${request.id}`}>
        {request.askerSessionUuid
          ? "Typed text is sent as your reply and waives nothing."
          : "No agent is waiting to read typed text, and it waives nothing."}{" "}
        To waive, use the “Waive criterion” button.
      </p>
    )}
    <form
      className={styles.shortAnswerForm}
      onSubmit={(e) => {
        e.preventDefault();
        const trimmed = value.trim();
        if (trimmed) onSubmit(trimmed, true);
      }}
    >
      <textarea
        className={styles.shortAnswerInput}
        value={value}
        rows={3}
        onChange={(e) => setValue(e.target.value)}
        onKeyDown={(e) => {
          // Enter inserts a newline; Ctrl/Cmd+Enter submits.
          if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing && value.trim()) {
            e.preventDefault();
            onSubmit(value.trim(), true);
          }
        }}
        aria-describedby={isWaiverRequest(request.questionText) ? `waiver-hint-${request.id}` : undefined}
        placeholder="Or type a free-form answer… (Ctrl+Enter to send)"
        disabled={busy}
        aria-label={`Answer for: ${request.questionText}`}
        data-testid={`guidance-answer-input-${request.id}`}
      />
      <button
        type="submit"
        className={styles.answerButton}
        disabled={busy || !value.trim()}
        data-testid={`guidance-answer-submit-${request.id}`}
      >
        Submit
      </button>
    </form>
    </>
  );
}
