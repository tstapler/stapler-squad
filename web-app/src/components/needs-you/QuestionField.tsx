"use client";

import { useId } from "react";
import { choiceTestId } from "./testIds";
import { draftError, textOnly, toggleChoice, typeText, NOT_NOW, type Draft, type Question } from "./model";
import * as styles from "./needsYou.css";

interface QuestionFieldProps {
  q: Question;
  draft: Draft;
  disabled: boolean;
  onChange: (next: Draft) => void;
  /** Ctrl/Cmd+Enter in an older row's text field, as on the older answer form. */
  onSend: () => void;
}

function textLabel(q: Question, d: Draft): string {
  if (q.kind === "text") return q.legacy ? "Your answer" : "Your answer (leave empty for “Not now”)";
  if (q.legacy) return "Or answer in your own words";
  return d.choices[0] === "revise" ? "What to change (required)" : "Comment (sent to the agent)";
}

/** Centres the field: "nearest" leaves a visible field under the card's sticky footer. */
const scrollIntoView = (e: React.FocusEvent<HTMLElement>) => e.currentTarget.scrollIntoView?.({ block: "center" });

/**
 * One question of any kind. Choices are toggle buttons, never radios: arrow keys on radios
 * would change the selection while someone browses (design/ux.md 3.1).
 */
export function QuestionField({ q, draft, disabled, onChange, onSend }: QuestionFieldProps) {
  const uid = useId();
  const labelId = `${uid}-prompt`;
  const error = draftError(q, draft);
  let hint = textOnly(q, draft)
    ? q.kind === "plan_review"
      ? "Text alone will not approve the plan. Choose an option to do that."
      : "Text alone will not waive or close anything. Choose an option to do that."
    : "";
  if (q.waiver && q.noReader) hint = "No agent is waiting to read typed text, and it waives nothing. To waive, choose “Waive criterion”.";
  // A text question offers only "Not now", the way to decline an ask that is all text (D4).
  const choices = q.kind === "text" ? q.choices.filter((c) => c.value === NOT_NOW) : q.choices;
  return (
    <div className={styles.question} role="group" aria-labelledby={labelId} data-testid={`ask-question-${q.key}`} data-kind={q.kind}>
      <p id={labelId} className={styles.prompt}>
        {q.prompt}
        {q.kind === "multi" && <span className={styles.why}> Choose any.</span>}
      </p>
      {q.why && <p className={styles.why}>{q.why}</p>}
      {q.evidence && <p className={styles.evidence}>{q.evidence}</p>}
      {choices.map((c) => (
        <button
          key={c.value}
          type="button"
          className={styles.choice}
          data-testid={choiceTestId(q.key, c.value)}
          aria-pressed={draft.choices.includes(c.value)}
          aria-disabled={disabled || undefined}
          onClick={() => !disabled && onChange(toggleChoice(q, draft, c.value))}
        >
          <span className={styles.choiceLabel}>
            {c.label}
            {q.recommended.includes(c.value) && c.value !== NOT_NOW && <span className={styles.tag}>Recommended</span>}
          </span>
          {c.effect && <span className={styles.effect}>{c.effect}</span>}
          {/* analytics-exempt */}
        </button>
      ))}
      <label className={styles.textLabel} htmlFor={`${uid}-text`}>
        {textLabel(q, draft)}
      </label>
      <textarea
        id={`${uid}-text`}
        className={styles.textarea}
        data-testid={`ask-text-${q.key}`}
        rows={q.kind === "text" ? 3 : 1}
        value={draft.text}
        readOnly={disabled}
        aria-invalid={error ? true : undefined}
        aria-describedby={hint || error ? `${uid}-hint` : undefined}
        onFocus={scrollIntoView}
        onChange={(e) => onChange(typeText(q, draft, e.target.value))}
        onKeyDown={(e) => {
          if (q.legacy && e.key === "Enter" && (e.ctrlKey || e.metaKey) && !e.nativeEvent.isComposing) {
            e.preventDefault();
            onSend();
          }
        }}
      />
      {(hint || error) && (
        <p id={`${uid}-hint`} className={styles.hint} role="status">
          {error || hint}
        </p>
      )}
    </div>
  );
}
