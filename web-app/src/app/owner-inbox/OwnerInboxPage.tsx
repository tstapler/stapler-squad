"use client";
// +feature: ui:owner-inbox-page

import { GuidanceAnswerErrors } from "@/components/guidance/GuidanceAnswerErrors";
import { OwnerActionCards } from "@/components/guidance/OwnerActionCards";
import { useGuidanceAnswering } from "@/components/guidance/useGuidanceAnswering";
import { useListAllPendingGuidanceRequestsQuery } from "@/lib/api/guidanceApi";
import { isOwnerActionRequest } from "@/lib/guidance/ownerAction";
import { ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE } from "@/components/needs-you/NeedsYouQueue";
import { useFeatureFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import { Redirect } from "@/lib/nav";
import * as styles from "./page.css";

/** With `ask_owner` stage:ui on, these requests live in the Review Queue's "Needs you". */
export function OwnerInboxPage() {
  const needsYou = useFeatureFlagValue(ASK_OWNER_FLAG, ASK_OWNER_UI_SCOPE);
  return needsYou ? <Redirect to="/review-queue" /> : <OwnerInboxList />;
}

/** Global list of request_owner_action requests still waiting on the owner. */
function OwnerInboxList() {
  const { data, isLoading, error } = useListAllPendingGuidanceRequestsQuery(undefined, { pollingInterval: 5000 });
  const answering = useGuidanceAnswering();

  const requests = (data ?? []).filter((r) => isOwnerActionRequest(r) && r.scope === "backlog-item" && r.itemId);

  return (
    <main className={styles.page} data-testid="owner-inbox">
      <h1 className={styles.title}>
        Owner Inbox <span className={styles.count}>{requests.length}</span>
      </h1>
      <GuidanceAnswerErrors errors={answering.errors} onDismiss={answering.dismissError} />
      {isLoading && <p className={styles.muted}>Loading…</p>}
      {!isLoading && error && <p className={styles.error}>Could not load requests.</p>}
      {!isLoading && !error && requests.length === 0 && (
        <p className={styles.muted} data-testid="owner-inbox-empty">
          Nothing is waiting on you.
        </p>
      )}
      <OwnerActionCards requests={requests} answering={answering} testIdPrefix="owner-inbox-item" />
    </main>
  );
}
