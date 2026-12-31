"use client";

import { useCallback, useMemo, useRef, useState } from "react";
import type { PlainAskAnswer, PlainAskEffect, PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { getErrorMessage } from "@/lib/utils/connectError";
import { sendRow, type RowSubmission } from "./sendRow";
import {
  groupEntries,
  initialDraft,
  isAnswered,
  keepSubmitted,
  safeRecommended,
  unsentQuestions,
  type Draft,
  type Entry,
  type Question,
  type Result,
} from "./model";

/** The two write paths; the page supplies them (guidanceApi), fixtures and tests fake them. */
export interface AnswerActions {
  submitAsk: (id: string, answers: PlainAskAnswer[]) => Promise<{ applied: boolean; request?: PlainGuidanceRequest; results: PlainAskEffect[] }>;
  answerLegacy: (
    id: string,
    answer: string,
    freeForm: boolean,
  ) => Promise<{ applied: boolean; notAppliedReason?: string; request?: PlainGuidanceRequest }>;
}

const DRAFT_PREFIX = "ssq:ask-draft:";

type RowDrafts = Record<string, Draft>;

/** Drafts live in local storage (not shared between devices); a blocked store leaves them in memory. */
function loadRow(rowId: string): RowDrafts {
  try {
    const parsed: unknown = JSON.parse(window.localStorage.getItem(DRAFT_PREFIX + rowId) ?? "{}");
    return parsed && typeof parsed === "object" ? (parsed as RowDrafts) : {};
  } catch {
    return {};
  }
}

function saveRow(rowId: string, drafts: RowDrafts | null): void {
  try {
    if (drafts) window.localStorage.setItem(DRAFT_PREFIX + rowId, JSON.stringify(drafts));
    else window.localStorage.removeItem(DRAFT_PREFIX + rowId);
  } catch {
    // the in-memory copy still holds the draft
  }
}

/** A stored draft whose choices the question no longer offers is dropped. */
function usable(q: Question, d: Draft | undefined): d is Draft {
  return !!d && typeof d.text === "string" && Array.isArray(d.choices) && d.choices.every((v) => q.choices.some((c) => c.value === v));
}

export interface NeedsYou {
  /** The source's entries, plus submitted ones it has since dropped. */
  entries: Entry[];
  draftOf: (q: Question) => Draft;
  setDraft: (q: Question, d: Draft) => void;
  acceptRecommended: (entry: Entry) => void;
  submit: (entry: Entry) => Promise<void>;
  busy: (entry: Entry) => boolean;
  results: (entry: Entry) => Result[];
}

/** Drafts, submission and results for every entry, shared by both layouts so switching entries loses nothing. */
export function useNeedsYou(actions: AnswerActions, requests: PlainGuidanceRequest[]): NeedsYou {
  const [submitted, setSubmitted] = useState<Record<string, { entry: Entry; index: number }>>({});
  const live = groupEntries(requests);
  const entries = keepSubmitted(live, Object.values(submitted));
  // Rows that join an entry later get no preselection: Submit must not send what the owner has not seen.
  const [firstRows, setFirstRows] = useState<Record<string, string[]>>({});
  const unrecorded = live.filter((e) => !firstRows[e.key]);
  if (unrecorded.length) {
    setFirstRows((all) => ({ ...all, ...Object.fromEntries(unrecorded.map((e) => [e.key, e.rows.map((r) => r.id)])) }));
  }
  const late = useMemo(
    () => new Set(groupEntries(requests).flatMap((e) => e.rows.map((r) => r.id).filter((id) => firstRows[e.key]?.includes(id) === false))),
    [requests, firstRows],
  );
  const [drafts, setDrafts] = useState<Record<string, RowDrafts>>({});
  const [outcomes, setOutcomes] = useState<Record<string, Result[]>>({});
  const [busyKeys, setBusyKeys] = useState<ReadonlySet<string>>(new Set());
  const inFlight = useRef(new Set<string>());

  const draftOf = useCallback(
    (q: Question): Draft => {
      const saved = (drafts[q.rowId] ?? loadRow(q.rowId))[q.id];
      if (usable(q, saved)) return saved;
      return late.has(q.rowId) ? { choices: [], text: "" } : initialDraft(q);
    },
    [drafts, late],
  );

  const setDraft = useCallback((q: Question, d: Draft) => {
    setDrafts((all) => {
      const row = { ...(all[q.rowId] ?? loadRow(q.rowId)), [q.id]: d };
      saveRow(q.rowId, row);
      return { ...all, [q.rowId]: row };
    });
  }, []);

  /** Fills only unchosen questions, so the owner's own picks stand. */
  const acceptRecommended = useCallback(
    (entry: Entry) => {
      if (inFlight.current.has(entry.key)) return;
      for (const q of unsentQuestions(entry, outcomes[entry.key] ?? [])) {
        const choices = safeRecommended(q);
        const draft = draftOf(q);
        if (choices.length && !draft.choices.length) setDraft(q, { choices, text: draft.text });
      }
    },
    [draftOf, outcomes, setDraft],
  );

  const forget = useCallback((rowId: string) => {
    saveRow(rowId, null);
    setDrafts((all) => ({ ...all, [rowId]: {} }));
  }, []);

  const record = useCallback((key: string, next: Result[]) => {
    setOutcomes((all) => ({ ...all, [key]: [...(all[key] ?? []).filter((r) => !next.some((n) => n.key === r.key)), ...next] }));
  }, []);

  /** Sends one row and reports each of its questions; a failure keeps the draft. */
  const send = useCallback(
    async (key: string, item: RowSubmission) => {
      try {
        const { results, sent } = await sendRow(actions, item);
        record(key, results);
        if (sent) forget(item.row.id);
      } catch (err) {
        const detail = getErrorMessage(err, "Could not send. Your answer is kept.");
        record(key, item.questions.map((q) => ({ key: q.key, prompt: q.prompt, tone: "error", label: "Not sent", detail })));
      }
    },
    [actions, forget, record],
  );

  const submit = useCallback(
    async (entry: Entry) => {
      if (inFlight.current.has(entry.key)) return;
      inFlight.current.add(entry.key);
      setBusyKeys(new Set(inFlight.current));
      const index = entries.findIndex((e) => e.key === entry.key);
      setSubmitted((all) => ({ ...all, [entry.key]: { entry, index } }));
      const unsent = unsentQuestions(entry, outcomes[entry.key] ?? []);
      try {
        // One by one, in order, so each row reports its own result.
        for (const row of entry.rows) {
          const questions = unsent.filter((q) => q.rowId === row.id);
          if (!questions.some((q) => isAnswered(q, draftOf(q)))) continue;
          await send(entry.key, { row, questions, draftOf });
        }
      } finally {
        inFlight.current.delete(entry.key);
        setBusyKeys(new Set(inFlight.current));
      }
    },
    [draftOf, entries, outcomes, send],
  );

  const busy = useCallback((entry: Entry) => busyKeys.has(entry.key), [busyKeys]);
  const results = useCallback((entry: Entry) => outcomes[entry.key] ?? [], [outcomes]);

  return { entries, draftOf, setDraft, acceptRecommended, submit, busy, results };
}
