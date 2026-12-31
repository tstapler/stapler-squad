import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { askAnswer, askResult, isAskRow, legacyAnswer, type Draft, type Question, type Result } from "./model";
import type { AnswerActions } from "./useNeedsYou";

export interface RowSubmission {
  row: PlainGuidanceRequest;
  questions: Question[];
  draftOf: (q: Question) => Draft;
}

const refusal = (stored: PlainGuidanceRequest | undefined) =>
  stored?.status === "cancelled"
    ? ({ tone: "warn", label: "Cancelled", detail: "The question was withdrawn. Nothing was sent." } as const)
    : ({ tone: "warn", label: "Already answered", detail: "Already answered elsewhere." } as const);

/** Sends one row through its own path. sent is false when the draft should be kept. */
export async function sendRow(actions: AnswerActions, { row, questions, draftOf }: RowSubmission): Promise<{ results: Result[]; sent: boolean }> {
  if (!isAskRow(row)) {
    const q = questions[0];
    const { answer, freeForm } = legacyAnswer(draftOf(q));
    const res = await actions.answerLegacy(row.id, answer, freeForm);
    const line = { key: q.key, prompt: q.prompt };
    if (!res.applied) return { sent: false, results: [{ ...line, ...refusal(res.request) }] };
    if (res.notAppliedReason) {
      return { sent: true, results: [{ ...line, tone: "error", label: "Not applied", detail: res.notAppliedReason }] };
    }
    return { sent: true, results: [{ ...line, tone: "ok", label: "Answered", detail: answer }] };
  }

  const answers = questions.map((q) => askAnswer(q, draftOf(q)));
  const res = await actions.submitAsk(row.id, answers);
  if (res.applied) {
    return { sent: true, results: questions.map((q, i) => askResult(q, answers[i], res.results.find((e) => e.questionId === q.id))) };
  }
  // A row is answered once: show what is stored, not what was just chosen.
  const stored = res.request;
  if (stored?.status === "cancelled") {
    return { sent: false, results: questions.map((q) => ({ key: q.key, prompt: q.prompt, ...refusal(stored) })) };
  }
  return {
    sent: false,
    results: questions.map((q) => ({
      ...askResult(
        q,
        stored?.askAnswers?.find((a) => a.questionId === q.id),
        stored?.askEffects?.find((e) => e.questionId === q.id),
      ),
      tone: "warn",
      label: "Already answered",
    })),
  };
}
