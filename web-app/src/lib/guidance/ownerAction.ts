import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";

/** Mirrors domain.OwnerActionQuestionPrefix: request_owner_action stamps it on the question text. */
export const OWNER_ACTION_PREFIX = "[Owner action] ";

export const isOwnerActionRequest = (r: Pick<PlainGuidanceRequest, "questionText">): boolean =>
  r.questionText.startsWith(OWNER_ACTION_PREFIX);

export const ownerActionQuestion = (r: Pick<PlainGuidanceRequest, "questionText">): string =>
  isOwnerActionRequest(r) ? r.questionText.slice(OWNER_ACTION_PREFIX.length) : r.questionText;

/** Mirrors domain.ParseOwnerActionWaiver's markers: the request offers to waive a criterion. */
export const isWaiverRequest = (questionText: string): boolean =>
  questionText.startsWith(OWNER_ACTION_PREFIX) &&
  /^\[waive (criterion \d+(, \d+)*|AC \d+)\] /.test(questionText.slice(OWNER_ACTION_PREFIX.length));

/** Mirrors domain.ParseWaiverDirective: an answer like "waive AC 1-3" waives on any owner-action request. */
export function isWaiverDirective(answer: string): boolean {
  const list = /^\s*(?:close\s*[:,]\s*)?(?:please\s+)?waive\s+(?:acceptance\s+)?(?:criteria|criterion|acs?)\s*((?:[#\d\s,&+-]|and|acs?)+?)\s*\.?\s*$/i.exec(answer)?.[1];
  if (!list) return false;
  const range = /(\d+)(?:\s*-\s*(?:acs?\s*)?#?(\d+))?/gi;
  const numbers = [...list.matchAll(range)].map((m) => [Number(m[1]), Number(m[2] ?? m[1])]);
  const inBounds = numbers.every(([from, to]) => from >= 1 && from <= to && to <= 200);
  return numbers.length > 0 && inBounds && /^(?:[\s,&+#]|and|acs?)*$/i.test(list.replace(range, " "));
}
