"use client";
// +feature: review-queue

import { useState, type ReactNode } from "react";
import type { Session } from "@/gen/session/v1/types_pb";
import { SessionStatus } from "@/gen/session/v1/types_pb";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { OwnerActionCards } from "@/components/guidance/OwnerActionCards";
import type { GuidanceAnswering } from "@/components/guidance/useGuidanceAnswering";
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
  count: number;
  entries: LaneEntry[];
  /** Replaces the entry rows, for lanes whose items are answered in place. */
  content?: ReactNode;
}

interface QueueDenseChromeProps {
  ownerActionRequests: PlainGuidanceRequest[];
  answering: GuidanceAnswering;
  planReviewItems: { id: string; title: string }[];
  workingSessions: Session[];
  onOpenBacklogItem: (itemId: string) => void;
  onOpenSession: (sessionId: string) => void;
  /** With `ask_owner` on: a chip that opens the "Needs you" view, in place of the Questions lane. */
  needsYou?: { count: number; failed?: boolean; open: () => void };
}

/** Replaces the three inline cards with one lane-chip row; entries keep the legacy `data-testid` names. */
export function QueueDenseChrome({
  ownerActionRequests, answering, planReviewItems, workingSessions, onOpenBacklogItem, onOpenSession, needsYou,
}: QueueDenseChromeProps) {
  const [openLane, setOpenLane] = useState<string | null>(null);
  const allLanes: Lane[] = [
    {
      key: "questions",
      label: "Questions",
      count: ownerActionRequests.length,
      entries: [],
      content: <OwnerActionCards requests={ownerActionRequests} answering={answering} testIdPrefix="owner-action-item" scroll />,
    },
    {
      key: "plans",
      label: "Plans",
      count: planReviewItems.length,
      entries: planReviewItems.map((p) => ({
        id: p.id, label: p.title, meta: "Plan awaiting approval",
        testId: `plan-review-item-${p.id}`, open: () => onOpenBacklogItem(p.id),
      })),
    },
    {
      key: "working",
      label: "Working",
      count: workingSessions.length,
      entries: workingSessions.map((s) => ({
        id: s.id, label: s.title,
        meta: s.status === SessionStatus.CREATING ? "Queued" : "In progress",
        testId: `working-session-${s.id}`, open: () => onOpenSession(s.id),
      })),
    },
  ];
  const lanes = allLanes.filter((lane) => lane.count > 0);

  const needsYouCount = needsYou?.count ?? 0;
  // A failed answer keeps the chip after its entry is gone: it is the only way back to the result.
  const showNeedsYou = needsYouCount > 0 || !!needsYou?.failed;
  if (lanes.length === 0 && !showNeedsYou) return null;
  const open = lanes.find((l) => l.key === openLane);
  return (
    <section aria-label="Other items needing you" data-testid="queue-dense-chrome">
      <div className={styles.laneRow}>
        {needsYou && showNeedsYou && (
          <button type="button" className={styles.touchButton} onClick={needsYou.open} data-testid="lane-chip-needs-you">
            {`Needs you ${needsYouCount}${needsYou.failed ? " · check answer" : ""}`}
            {/* analytics-exempt */}
          </button>
        )}
        {lanes.map((lane) => (
          <LaneChip
            key={lane.key}
            laneKey={lane.key}
            label={lane.label}
            count={lane.count}
            pressed={openLane === lane.key}
            panelId={`lane-panel-${lane.key}`}
            onToggle={() => setOpenLane(openLane === lane.key ? null : lane.key)}
          />
        ))}
      </div>
      {open && (
        <div className={styles.lanePanel} id={`lane-panel-${open.key}`} data-testid={`lane-panel-${open.key}`}>
          {open.content}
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
