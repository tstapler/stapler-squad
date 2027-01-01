"use client";
// +feature: review-queue

import { useCallback, useEffect, useMemo, useRef } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { ownerActionQuestion } from "@/lib/guidance/ownerAction";
import { buildQueueSequence, sequenceKey, sequencePosition, stepTarget, type QueueSequence } from "./buildQueueSequence";

export type StepHop = { kind: "session"; id: string } | { kind: "backlog"; itemId: string } | { kind: "needs-you"; rowId: string };

interface Options {
  sessions: readonly Session[];
  ownerActionRequests: readonly PlainGuidanceRequest[];
  planReviewItems: readonly { id: string; title: string }[];
  selectedId: string | null;
  needsYou?: readonly { id: string; label: string }[];
}

/** The dense queue's one sequence for the open session, plus the step lookups every stepper shares. */
export function useQueueSequence({ sessions, ownerActionRequests, planReviewItems, selectedId, needsYou }: Options) {
  const sequence: QueueSequence = useMemo(() => buildQueueSequence({
    sessions: sessions.map((s) => ({ id: s.id, title: s.title })),
    ownerActions: ownerActionRequests.map((r) => ({ id: r.id, itemId: r.itemId, label: ownerActionQuestion(r) })),
    plans: planReviewItems,
    needsYou,
  }), [sessions, ownerActionRequests, planReviewItems, needsYou]);

  const selectedKey = selectedId === null ? null : sequenceKey("session", selectedId);
  const lastSeen = useRef<{ key: string; index: number } | null>(null);
  const position = sequencePosition(sequence, selectedKey);
  useEffect(() => {
    if (selectedKey !== null && position > 0) lastSeen.current = { key: selectedKey, index: position - 1 };
  }, [selectedKey, position]);

  const resolveStep = useCallback((direction: 1 | -1): StepHop | undefined => {
    const lastIndex = selectedKey !== null && lastSeen.current?.key === selectedKey ? lastSeen.current.index : undefined;
    const entry = stepTarget(sequence, selectedKey, direction, lastIndex);
    if (!entry) return undefined;
    if (entry.kind === "needs-you") return { kind: "needs-you", rowId: entry.id };
    return entry.kind === "session" ? { kind: "session", id: entry.id } : { kind: "backlog", itemId: entry.backlogItemId ?? entry.id };
  }, [sequence, selectedKey]);

  const nextLabel = selectedKey === null ? undefined : stepTarget(sequence, selectedKey, 1)?.label;
  return { sequence, total: sequence.length, position, resolveStep, nextLabel };
}
