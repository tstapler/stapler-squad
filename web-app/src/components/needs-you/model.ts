import type { PlainAsk, PlainAskAnswer, PlainAskChoice, PlainAskEffect, PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { isOwnerActionRequest, isWaiverDirective, isWaiverRequest, ownerActionQuestion } from "@/lib/guidance/ownerAction";

/** Server limits (session/domain/ask_answer.go), in UTF-8 bytes. */
export const MAX_ANSWER_TEXT = 4000;
export const MAX_COMMENT = 2000;

export const NOT_NOW = "not_now";

/** Mirrors domain.OwnerActionWaiveResponse: the one answer that waives on an older waiver request. */
export const LEGACY_WAIVE_ANSWER = "Waive criterion";

/** One entry per item, else per session: the rows the owner answers together. */
export interface Entry {
  key: string;
  title: string;
  /** "Backlog item" or "Session". */
  who: string;
  itemId?: string;
  sessionUuid?: string;
  createdAtSeconds: number;
  rows: PlainGuidanceRequest[];
}

type AskRow = PlainGuidanceRequest & { ask: PlainAsk };

export const isAskRow = (r: PlainGuidanceRequest): r is AskRow => !!r.ask && (r.askVersion ?? 0) > 0;

/** A mirrored or structured row keeps its own send button or "Open session"; it is not part of Submit. */
export const isMirroredRow = (r: PlainGuidanceRequest): boolean => !isAskRow(r) && (r.questions?.length ?? 0) > 0;

const seconds = (r: PlainGuidanceRequest): number => Number(r.createdAt?.seconds ?? 0);

const rowTitle = (r: PlainGuidanceRequest): string => r.ask?.title ?? ownerActionQuestion(r);

export function groupEntries(requests: PlainGuidanceRequest[]): Entry[] {
  const byKey = new Map<string, PlainGuidanceRequest[]>();
  for (const r of requests) {
    const key = r.itemId ? `item:${r.itemId}` : r.sessionUuid ? `session:${r.sessionUuid}` : `row:${r.id}`;
    byKey.set(key, [...(byKey.get(key) ?? []), r]);
  }
  return [...byKey].map(([key, rows]) => {
    const ordered = [...rows].sort((a, b) => Number(isAskRow(b)) - Number(isAskRow(a)) || seconds(a) - seconds(b));
    const first = ordered.find((r) => r.status === "pending") ?? ordered[0];
    return {
      key,
      rows: ordered,
      title: rowTitle(first),
      who: first.itemId ? "Backlog item" : "Session",
      itemId: first.itemId || undefined,
      sessionUuid: first.sessionUuid || undefined,
      createdAtSeconds: Math.min(...rows.map(seconds)),
    };
  });
}

/** The entry holding a row, for a `?ask=<id>` link. */
export const entryOfRow = (entries: Entry[], rowId: string | undefined): Entry | undefined =>
  rowId ? entries.find((e) => e.rows.some((r) => r.id === rowId)) : undefined;

/** One question as the form shows it, from a batched ask or an older single-question row. */
export interface Question {
  key: string;
  rowId: string;
  id: string;
  kind: string;
  /** An older row, submitted through AnswerGuidanceRequest: one string, no "Not now". */
  legacy: boolean;
  /** A legacy waiver request: typed text waives nothing. */
  waiver: boolean;
  /** A legacy owner-action request: a typed waiver directive on it waives. */
  ownerAction: boolean;
  /** No session is waiting to read typed text (a reviewer escalation). */
  noReader: boolean;
  prompt: string;
  why: string;
  evidence: string;
  choices: PlainAskChoice[];
  recommended: string[];
}

const plainChoice = (value: string, label = value): PlainAskChoice => ({ value, label, effect: "", preselectable: true });

function legacyQuestion(r: PlainGuidanceRequest): Question {
  const yesNo = [plainChoice("yes", "Yes"), plainChoice("no", "No")];
  const choices = r.questionType === "yes-no" ? yesNo : r.questionType === "multiple-choice" ? r.options.map((o) => plainChoice(o)) : [];
  return {
    key: `${r.id}:legacy`,
    rowId: r.id,
    id: "legacy",
    kind: choices.length ? "single" : "text",
    legacy: true,
    waiver: isWaiverRequest(r.questionText),
    ownerAction: isOwnerActionRequest(r),
    noReader: !r.askerSessionUuid,
    prompt: ownerActionQuestion(r),
    why: isOwnerActionRequest(r) ? "The agent is waiting for your decision." : "",
    evidence: "",
    choices,
    recommended: [],
  };
}

export function rowQuestions(r: PlainGuidanceRequest): Question[] {
  if (!isAskRow(r)) return isMirroredRow(r) ? [] : [legacyQuestion(r)];
  return r.ask.questions.map((q) => ({
    key: `${r.id}:${q.id}`,
    rowId: r.id,
    id: q.id,
    kind: q.kind,
    legacy: false,
    waiver: false,
    ownerAction: false,
    noReader: false,
    prompt: q.prompt,
    why: q.why,
    evidence: q.evidence,
    choices: q.choices ?? [],
    recommended: q.recommended ?? [],
  }));
}

/** Questions of the rows still waiting. */
export const pendingQuestions = (entry: Entry): Question[] => entry.rows.filter((r) => r.status === "pending").flatMap(rowQuestions);

/** Pending questions this tab has not already sent; a "Not sent" one can be retried. */
export function unsentQuestions(entry: Entry, results: Result[]): Question[] {
  const done = new Set(results.filter((r) => r.label !== "Not sent").map((r) => r.key));
  return pendingQuestions(entry).filter((q) => !done.has(q.key));
}

/** A submitted entry the source has dropped stays, closed, so its results can still be read. */
export function keepSubmitted(live: Entry[], submitted: { entry: Entry; index: number }[]): Entry[] {
  const out = [...live];
  for (const { entry, index } of [...submitted].sort((a, b) => a.index - b.index)) {
    if (out.some((e) => e.key === entry.key)) continue;
    out.splice(index, 0, { ...entry, rows: entry.rows.map((r) => ({ ...r, status: "closed" })) });
  }
  return out;
}

export interface Draft {
  choices: string[];
  /** A text question's answer, or a comment on a choice question. */
  text: string;
}

/** The recommended choices that may be preselected or bulk-accepted: never waive, approve or close. */
export const safeRecommended = (q: Question): string[] =>
  q.recommended.filter((v) => q.choices.some((c) => c.value === v && c.preselectable));

export const initialDraft = (q: Question): Draft => ({ choices: safeRecommended(q), text: "" });

export const isAnswered = (q: Question, d: Draft): boolean => d.choices.length > 0 || d.text.trim() !== "";

/** A legacy answer is one string and a text question's only choice is "Not now": choice and text exclude each other. */
const eitherOr = (q: Question) => q.legacy || q.kind === "text";

/** Toggles a choice. "Not now" excludes every other choice. */
export function toggleChoice(q: Question, d: Draft, value: string): Draft {
  const on = d.choices.includes(value);
  let choices: string[];
  if (on) choices = d.choices.filter((c) => c !== value);
  else if (q.kind !== "multi" || value === NOT_NOW) choices = [value];
  else choices = [...d.choices.filter((c) => c !== NOT_NOW), value];
  return { choices, text: eitherOr(q) ? "" : d.text };
}

export const typeText = (q: Question, d: Draft, text: string): Draft => ({ choices: eitherOr(q) && text ? [] : d.choices, text });

/** True when the owner typed a comment on a choice that changes state but picked nothing. */
export const textOnly = (q: Question, d: Draft): boolean =>
  (q.waiver || q.choices.some((c) => !c.preselectable)) && d.choices.length === 0 && d.text.trim() !== "";

const bytes = (s: string) => new TextEncoder().encode(s).length;

/** Why this draft cannot be sent, else "". */
export function draftError(q: Question, d: Draft): string {
  const text = d.text.trim();
  if (q.kind === "plan_review" && d.choices[0] === "revise" && !text) return "Say what to change before sending the plan back.";
  const limit = q.kind === "text" ? MAX_ANSWER_TEXT : MAX_COMMENT;
  return !q.legacy && bytes(text) > limit ? "This text is too long." : "";
}

/** SubmitAsk takes exactly one answer per question: a skipped one is sent as "Not now" (plan decision D4). */
export function askAnswer(q: Question, d: Draft): PlainAskAnswer {
  const text = d.text.trim();
  if (q.kind === "text") {
    return { questionId: q.id, choices: text ? [] : [NOT_NOW], text, comment: "" };
  }
  return { questionId: q.id, choices: d.choices.length ? d.choices : [NOT_NOW], text: "", comment: text };
}

/** The string an older row stores; freeForm marks typed text, which never waives anything. */
export function legacyAnswer(d: Draft): { answer: string; freeForm: boolean } {
  return d.choices.length ? { answer: d.choices[0], freeForm: false } : { answer: d.text.trim(), freeForm: true };
}

const EFFECT_SUMMARY: Record<string, (n: number) => string> = {
  waive: (n) => `waive ${n} ${n === 1 ? "criterion" : "criteria"}`,
  keep: (n) => `keep ${n} ${n === 1 ? "criterion" : "criteria"}`,
  approve: () => "approve the plan",
  revise: () => "send the plan back",
  close: () => "close the item",
  retry: () => "retry the item",
  waiver: () => "waive what the waiver request names",
  directive: () => "waive the criteria your answer names",
  answer: (n) => `send ${n} ${n === 1 ? "answer" : "answers"}`,
  note: (n) => `send ${n} ${n === 1 ? "note that changes" : "notes that change"} nothing`,
};

function summaryKind(q: Question, d: Draft): string {
  // A comment without a choice is sent as "Not now", so it changes nothing.
  const commentOnly = !q.legacy && q.kind !== "text" && d.choices.length === 0;
  if (commentOnly || textOnly(q, d)) return "note";
  if (q.ownerAction && !q.waiver && isWaiverDirective(legacyAnswer(d).answer)) return "directive";
  const choice = d.choices[0];
  if (choice === NOT_NOW) return "";
  if (q.waiver && choice === LEGACY_WAIVE_ANSWER) return "waiver";
  const serverChoice = q.kind === "waive_criterion" || q.kind === "plan_review" || q.kind === "item_disposition";
  return serverChoice && choice ? choice : "answer";
}

export interface Plan {
  /** Questions with a choice or text; Submit needs at least one. */
  answered: number;
  total: number;
  error: string;
  summary: string;
}

/** What Submit will do, said before it is pressed. */
export function planSubmit(questions: Question[], draftOf: (q: Question) => Draft): Plan {
  const answered = questions.filter((q) => isAnswered(q, draftOf(q)));
  const error = answered.map((q) => draftError(q, draftOf(q))).find(Boolean) ?? "";
  if (answered.length === 0) return { answered: 0, total: questions.length, error, summary: "Nothing chosen yet." };

  const counts = new Map<string, number>();
  for (const q of answered) {
    const kind = summaryKind(q, draftOf(q));
    if (kind) counts.set(kind, (counts.get(kind) ?? 0) + 1);
  }
  const effects = [...counts].map(([kind, n]) => (EFFECT_SUMMARY[kind] ?? EFFECT_SUMMARY.answer)(n));
  const touched = new Set(answered.map((q) => q.rowId));
  const unanswered = questions.filter((q) => !answered.includes(q));
  const notNow =
    answered.filter((q) => draftOf(q).choices[0] === NOT_NOW).length + unanswered.filter((q) => !q.legacy && touched.has(q.rowId)).length;
  const waiting = unanswered.filter((q) => q.legacy || !touched.has(q.rowId)).length;

  const parts = [effects.length ? `Submit will: ${effects.join(", ")}.` : "Submit will change nothing."];
  if (notNow) parts.push(`${notNow} answered "Not now".`);
  if (waiting) parts.push(`${waiting} left waiting.`);
  return { answered: answered.length, total: questions.length, error, summary: parts.join(" ") };
}

export type Tone = "ok" | "warn" | "error";

/** One line of the result list. */
export interface Result {
  key: string;
  prompt: string;
  tone: Tone;
  label: string;
  detail: string;
}

/** What one answered question of a batched ask did. */
export function askResult(q: Question, answer: PlainAskAnswer | undefined, effect: PlainAskEffect | undefined): Result {
  const base = { key: q.key, prompt: q.prompt };
  const picked = (answer?.choices ?? []).map((v) => q.choices.find((c) => c.value === v));
  const labels = picked.map((c) => c?.label).filter(Boolean).join(", ");
  const said = answer?.text || answer?.comment;
  const quoted = said ? ` Your text: "${said}"` : "";
  if (effect?.status === "refused") return { ...base, tone: "error", label: "Failed", detail: `${labels}: ${effect.reason}${quoted}` };
  if (effect?.status === "pending") return { ...base, tone: "warn", label: "Pending", detail: `${labels}: not applied yet.${quoted}` };
  if (effect?.status === "applied") {
    return { ...base, tone: "ok", label: "Applied", detail: `${picked[0]?.effect || labels}${quoted}` };
  }
  if (answer?.choices?.[0] === NOT_NOW) return { ...base, tone: "warn", label: "Not now", detail: `Nothing changed.${quoted}` };
  return { ...base, tone: "ok", label: "Answered", detail: `${labels}${quoted}`.trim() };
}

/** Result lines for a row the server already reports as answered. */
export function storedResults(row: PlainGuidanceRequest): Result[] {
  if (row.status !== "answered") return [];
  if (!isAskRow(row)) {
    if (isMirroredRow(row)) return [];
    return [{ key: `${row.id}:legacy`, prompt: ownerActionQuestion(row), tone: "ok", label: "Answered", detail: row.answer }];
  }
  return rowQuestions(row).map((q) =>
    askResult(
      q,
      row.askAnswers?.find((a) => a.questionId === q.id),
      row.askEffects?.find((e) => e.questionId === q.id),
    ),
  );
}
