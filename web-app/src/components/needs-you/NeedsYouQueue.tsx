"use client";
// +feature: review-queue

import { useMemo } from "react";
import { useAnswerGuidanceRequestMutation, useSubmitAskMutation, type PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { useGuidanceAnswering } from "@/components/guidance/useGuidanceAnswering";
import { ModalFrame } from "@/components/ui/ModalFrame";
import { NeedsYouCards, type NeedsYouProps } from "./NeedsYouCards";
import { NeedsYouSplitView } from "./NeedsYouSplit";
import { useNeedsYou, type AnswerActions } from "./useNeedsYou";
import * as styles from "./needsYou.css";

export const ASK_OWNER_FLAG = "ask_owner";
export const ASK_OWNER_UI_SCOPE = "stage:ui";

/** RTK rejects with a plain object; the form's error line reads an Error. */
async function unwrapped<T>(call: { unwrap: () => Promise<T> }): Promise<T> {
  try {
    return await call.unwrap();
  } catch (err) {
    const message = (err as { error?: unknown } | undefined)?.error;
    throw typeof message === "string" ? new Error(message) : err;
  }
}

interface NeedsYouQueueProps {
  requests: PlainGuidanceRequest[];
  focus?: NeedsYouProps["focus"];
  onOpenSession?: (sessionUuid: string) => void;
}

/** The server-backed write paths for both layouts. */
function useNeedsYouProps({ requests, focus, onOpenSession }: NeedsYouQueueProps): NeedsYouProps {
  const [submitAsk] = useSubmitAskMutation();
  const [answerGuidanceRequest] = useAnswerGuidanceRequestMutation();
  const mirrored = useGuidanceAnswering();
  const actions = useMemo<AnswerActions>(
    () => ({
      submitAsk: (id, answers) => unwrapped(submitAsk({ id, answers })),
      answerLegacy: (id, answer, freeForm) => unwrapped(answerGuidanceRequest({ id, answer, freeForm })),
    }),
    [submitAsk, answerGuidanceRequest],
  );
  return {
    requests,
    actions,
    focus,
    onOpenSession,
    mirroredSends: mirrored,
    onAnswerMirrored: (id, answer) => {
      const request = requests.find((r) => r.id === id);
      if (request) void mirrored.submitAnswer(request, answer);
    },
  };
}

/** The legacy layout's group, above the queue. */
export function NeedsYouInPage(props: NeedsYouQueueProps) {
  const needsYou = useNeedsYouProps(props);
  return (
    <div className={styles.inPage}>
      <NeedsYouCards {...needsYou} />
    </div>
  );
}

type NeedsYouOverlayProps = NeedsYouQueueProps & { open: boolean; loading?: boolean; onClose: () => void };

/** The dense layout's full-screen view; its answering state outlives the modal. */
export function NeedsYouOverlay({ open, loading, onClose, ...props }: NeedsYouOverlayProps) {
  const needsYou = useNeedsYouProps(props);
  const state = useNeedsYou(needsYou.actions, needsYou.requests);
  if (!open) return null;
  return (
    <ModalFrame onClose={onClose} size="full" label="Needs you" className={styles.overlay} testIds={{ panel: "needs-you-overlay" }}>
      <div className={styles.overlayBar}>
        <button type="button" className={styles.button} data-testid="needs-you-close" onClick={onClose}>
          Close
          {/* analytics-exempt */}
        </button>
      </div>
      <div className={styles.overlayBody}>
        {loading ? <p className={styles.empty} role="status">Loading…</p> : <NeedsYouSplitView {...needsYou} state={state} />}
      </div>
    </ModalFrame>
  );
}
