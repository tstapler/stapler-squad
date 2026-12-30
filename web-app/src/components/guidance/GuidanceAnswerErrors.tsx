"use client";

import { ownerActionQuestion } from "@/lib/guidance/ownerAction";
import type { GuidanceAnswering } from "./useGuidanceAnswering";
import * as styles from "./GuidanceRequestPanel.css";

const QUESTION_PREVIEW = 80;

const preview = (questionText: string): string => {
  const q = ownerActionQuestion({ questionText });
  return q.length > QUESTION_PREVIEW ? `${q.slice(0, QUESTION_PREVIEW)}…` : q;
};

/** One alert per request whose answer failed or was not applied. */
export function GuidanceAnswerErrors({ errors, onDismiss }: { errors: GuidanceAnswering["errors"]; onDismiss: (id: string) => void }) {
  return (
    <>
      {Object.entries(errors).map(([id, { question, message }]) => (
        <p key={id} className={styles.errorText} role="alert" data-testid={`guidance-answer-error-${id}`}>
          “{preview(question)}”: {message}{" "}
          <button type="button" className={styles.answerButton} onClick={() => onDismiss(id)} data-testid={`guidance-answer-error-dismiss-${id}`}>
            {/* analytics-exempt */}
            Dismiss
          </button>
        </p>
      ))}
    </>
  );
}
