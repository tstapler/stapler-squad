"use client";

import { Link } from "@/lib/nav";
import type { PlainGuidanceRequest } from "@/lib/api/guidanceApi";
import { ownerActionQuestion } from "@/lib/guidance/ownerAction";
import { LegacyAnswerForm } from "./LegacyAnswerForm";
import type { GuidanceAnswering } from "./useGuidanceAnswering";
import * as styles from "./GuidanceRequestPanel.css";

interface OwnerActionCardsProps {
  requests: PlainGuidanceRequest[];
  answering: GuidanceAnswering;
  testIdPrefix: string;
  /** Caps the height and scrolls, for surfaces that share the screen with a queue. */
  scroll?: boolean;
}

/** Pending request_owner_action cards, shared by the Owner Inbox and both Review Queue layouts. */
export function OwnerActionCards({ requests, answering, testIdPrefix, scroll }: OwnerActionCardsProps) {
  return (
    <ul className={scroll ? `${styles.ownerCards} ${styles.ownerCardsScroll}` : styles.ownerCards}>
      {requests.map((r) => (
        <li key={r.id} className={styles.ownerCard} data-testid={`${testIdPrefix}-${r.id}`}>
          <p className={styles.ownerCardQuestion}>{ownerActionQuestion(r)}</p>
          <Link href={`/backlog?item=${r.itemId}`} className={styles.ownerCardLink}>
            Open backlog item
          </Link>
          <LegacyAnswerForm
            request={r}
            busy={answering.busyIds.has(r.id)}
            onSubmit={(answer, freeForm) => void answering.submitAnswer(r, answer, freeForm)}
            draft={answering.drafts[r.id] ?? ""}
            onDraftChange={(value) => answering.setDraft(r.id, value)}
          />
        </li>
      ))}
    </ul>
  );
}
