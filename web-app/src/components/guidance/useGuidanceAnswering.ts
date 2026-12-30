"use client";

import { useState, useCallback } from "react";
import { useAnswerGuidanceRequestMutation } from "@/lib/api/guidanceApi";
import { getErrorMessage } from "@/lib/utils/connectError";

/** The answer mutation plus in-flight and error state, shared by every surface that answers a request. */
export function useGuidanceAnswering() {
  const [answerGuidanceRequest] = useAnswerGuidanceRequestMutation();
  const [answeringId, setAnsweringId] = useState<string | null>(null);
  const [answerError, setAnswerError] = useState<string | null>(null);

  const submitAnswer = useCallback(
    async (id: string, answer: string, freeForm?: boolean) => {
      setAnsweringId(id);
      setAnswerError(null);
      try {
        const result = await answerGuidanceRequest({ id, answer, freeForm }).unwrap();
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

export type GuidanceAnswering = ReturnType<typeof useGuidanceAnswering>;
