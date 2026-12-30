"use client";

import { useState, useCallback } from "react";
import { useAnswerGuidanceRequestMutation, type PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { getErrorMessage } from "@/lib/utils/connectError";

/** A failed or unapplied answer; keeps the question text because its card may be gone. */
export interface AnswerError {
  question: string;
  message: string;
}

function without<T>(record: Record<string, T>, key: string): Record<string, T> {
  const next = { ...record };
  delete next[key];
  return next;
}

/** The answer mutation plus per-request in-flight, error and draft state, shared by every surface that answers a request. */
export function useGuidanceAnswering() {
  const [answerGuidanceRequest] = useAnswerGuidanceRequestMutation();
  const [busyIds, setBusyIds] = useState<ReadonlySet<string>>(new Set());
  const [errors, setErrors] = useState<Record<string, AnswerError>>({});
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  const setDraft = useCallback((id: string, value: string) => setDrafts((d) => ({ ...d, [id]: value })), []);

  const dismissError = useCallback((id: string) => setErrors((e) => without(e, id)), []);

  const submitAnswer = useCallback(
    async (request: Pick<PlainGuidanceRequest, "id" | "questionText">, answer: string, freeForm?: boolean) => {
      const { id, questionText: question } = request;
      const fail = (message: string) => setErrors((e) => ({ ...e, [id]: { question, message } }));
      setBusyIds((ids) => new Set(ids).add(id));
      setErrors((e) => without(e, id));
      try {
        const result = await answerGuidanceRequest({ id, answer, freeForm }).unwrap();
        if (!result.applied) {
          fail("This question was already answered by someone else.");
        } else {
          setDrafts((d) => without(d, id));
          if (result.notAppliedReason) fail(`Not applied: ${result.notAppliedReason}`);
        }
      } catch (err) {
        fail(getErrorMessage(err, "Failed to submit answer. It may no longer be pending — reload and try again."));
      } finally {
        setBusyIds((ids) => {
          const next = new Set(ids);
          next.delete(id);
          return next;
        });
      }
    },
    [answerGuidanceRequest]
  );

  return { busyIds, errors, drafts, setDraft, dismissError, submitAnswer };
}

export type GuidanceAnswering = ReturnType<typeof useGuidanceAnswering>;
