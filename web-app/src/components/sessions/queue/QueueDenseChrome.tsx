"use client";
// +feature: review-queue

import { useMemo, useState } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { SessionStatus } from "@/gen/session/v1/types_pb";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { ownerActionQuestion } from "@/lib/guidance/ownerAction";
import { LaneChip } from "./LaneChip";
import * as styles from "./QueueChrome.css";

interface LaneEntry {
  id: string;
  label: string;
  meta: string;
  testId: string;
  open: () => void;
}

interface Lane {
  key: string;
  label: string;
  entries: LaneEntry[];
}

interface QueueDenseChromeProps {
  ownerActionRequests: PlainGuidanceRequest[];
  planReviewItems: { id: string; title: string }[];
  workingSessions: Session[];
  onOpenBacklogItem: (itemId: string) => void;
  onOpenSession: (sessionId: string) => void;
}

/** Replaces the three inline cards with one lane-chip row; entries keep the legacy `data-testid` names. */
export function QueueDenseChrome({
  ownerActionRequests, planReviewItems, workingSessions, onOpenBacklogItem, onOpenSession,
}: QueueDenseChromeProps) {
  const [openLane, setOpenLane] = useState<string | null>(null);
  const lanes = useMemo<Lane[]>(() => [
    {
      key: "questions",
      label: "Questions",
      entries: ownerActionRequests.map((r) => ({
        id: r.id, label: ownerActionQuestion(r), meta: "Waiting for your decision",
        testId: `owner-action-item-${r.id}`, open: () => onOpenBacklogItem(r.itemId ?? ""),
      })),
    },
    {
      key: "plans",
      label: "Plans",
      entries: planReviewItems.map((p) => ({
        id: p.id, label: p.title, meta: "Plan awaiting approval",
        testId: `plan-review-item-${p.id}`, open: () => onOpenBacklogItem(p.id),
      })),
    },
    {
      key: "working",
      label: "Working",
      entries: workingSessions.map((s) => ({
        id: s.id, label: s.title,
        meta: s.status === SessionStatus.CREATING ? "Queued" : "In progress",
        testId: `working-session-${s.id}`, open: () => onOpenSession(s.id),
      })),
    },
  ].filter((lane) => lane.entries.length > 0), [ownerActionRequests, planReviewItems, workingSessions, onOpenBacklogItem, onOpenSession]);

  if (lanes.length === 0) return null;
  const open = lanes.find((l) => l.key === openLane);
  return (
    <section aria-label="Other items needing you" data-testid="queue-dense-chrome">
      <div className={styles.laneRow}>
        {lanes.map((lane) => (
          <LaneChip
            key={lane.key}
            laneKey={lane.key}
            label={lane.label}
            count={lane.entries.length}
            pressed={openLane === lane.key}
            panelId={`lane-panel-${lane.key}`}
            onToggle={() => setOpenLane(openLane === lane.key ? null : lane.key)}
          />
        ))}
      </div>
      {open && (
        <div className={styles.lanePanel} id={`lane-panel-${open.key}`} data-testid={`lane-panel-${open.key}`}>
          {open.entries.map((e) => (
            <button key={e.id} type="button" className={styles.laneEntry} onClick={e.open} data-testid={e.testId}>{/* analytics-exempt */}
              <span>{e.label}</span>
              <span>{e.meta}</span>
            </button>
          ))}
        </div>
      )}
    </section>
  );
}
