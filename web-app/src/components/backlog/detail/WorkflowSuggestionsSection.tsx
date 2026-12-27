"use client";
// +feature: backlog:workflow-suggestions

import { useState } from "react";
import type { BacklogItem, WorkflowSuggestion, UseBacklogServiceReturn as BacklogServiceApi } from "@/lib/hooks/useBacklogService";
import { useAnalytics } from "@/lib/analytics";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { DIAGNOSE_SESSION_PANEL_FLAG } from "@/lib/backlog/sessionKind";
import { StatusChangeConfirmModal } from "./StatusChangeConfirmModal";
import * as styles from "./DiagnoseSessionPanel.css";

const ACTION_LABELS: Record<string, string> = {
  transition_status: "Transition",
  set_config: "Config",
  operator_note: "Note",
};

export interface WorkflowSuggestionsSectionProps {
  item: BacklogItem;
  onDismiss: (itemId: string, suggestionId: string) => Promise<void>;
  /** Supplying both apply callbacks turns on the Apply button for transition_status suggestions that name a target. */
  onTransitionStatus?: BacklogServiceApi["transitionStatus"];
  onArchiveItem?: (itemId: string) => Promise<boolean>;
}

/** True when the suggestion carries a concrete status change the operator can apply. */
export function isApplicableSuggestion(w: WorkflowSuggestion): boolean {
  return w.actionType === "transition_status" && !!w.targetStatus;
}

/** Dismissible operator recommendations posted by diagnose sessions; renders nothing when none are active. */
export function WorkflowSuggestionsSection({ item, onDismiss, onTransitionStatus, onArchiveItem }: WorkflowSuggestionsSectionProps) {
  const { track } = useAnalytics();
  const enabled = useFeatureFlag(DIAGNOSE_SESSION_PANEL_FLAG);
  const [dismissedLocally, setDismissedLocally] = useState<Set<string>>(new Set());
  const [failedId, setFailedId] = useState<string | null>(null);
  const [applying, setApplying] = useState<WorkflowSuggestion | null>(null);
  const canApply = !!onTransitionStatus && !!onArchiveItem;

  const active = (item.workflowSuggestions ?? []).filter((w) => !w.dismissed && !dismissedLocally.has(w.suggestionId));
  if (!enabled || active.length === 0) return null;

  const handleDismiss = async (suggestionId: string) => {
    setFailedId(null);
    try {
      await onDismiss(item.id, suggestionId);
      track({ name: "backlog_dismiss_workflow_suggestion", category: "user_action", component: "WorkflowSuggestionsSection", labels: {} });
      setDismissedLocally((prev) => new Set(prev).add(suggestionId));
    } catch {
      setFailedId(suggestionId);
    }
  };

  const openApply = (w: WorkflowSuggestion) => {
    track({ name: "backlog_open_apply_workflow_suggestion", category: "user_action", component: "WorkflowSuggestionsSection", labels: { target_status: w.targetStatus } });
    setApplying(w);
  };

  const handleApply = async (w: WorkflowSuggestion) => {
    // Both callbacks resolve falsy on a silent no-op (no client); that must not count as applied.
    const applied =
      w.targetStatus === "archived"
        ? await onArchiveItem?.(item.id)
        : await onTransitionStatus?.(item.id, w.targetStatus, { expectedStatus: item.status, expectedUpdatedAt: item.updatedAtRaw });
    if (!applied) throw new Error("Could not apply the status change.");
    track({ name: "backlog_apply_workflow_suggestion", category: "user_action", component: "WorkflowSuggestionsSection", labels: { target_status: w.targetStatus } });
    // The status change already landed; a failed dismissal only leaves a stale card, so it must not reopen the error state.
    try {
      await onDismiss(item.id, w.suggestionId);
    } catch {
      try {
        await onDismiss(item.id, w.suggestionId);
      } catch {
        /* the card is still hidden locally below */
      }
    }
    setDismissedLocally((prev) => new Set(prev).add(w.suggestionId));
    setApplying(null);
  };

  return (
    <section aria-label="Workflow suggestions" data-testid="workflow-suggestions">
      {active.map((w) => (
        <div key={w.suggestionId} className={styles.suggestionCard} data-testid="workflow-suggestion-card">
          <span>{ACTION_LABELS[w.actionType] ?? w.actionType}</span>
          <span className={styles.suggestionText}>{w.recommendation}</span>
          {failedId === w.suggestionId && <span role="alert">Could not dismiss. Try again.</span>}
          {canApply && isApplicableSuggestion(w) && w.targetStatus !== item.status && (
            <button type="button" className={styles.applyButton} onClick={() => openApply(w)}>
              {/* analytics-exempt */}
              Apply
            </button>
          )}
          <button type="button" className={styles.dismissButton} onClick={() => void handleDismiss(w.suggestionId)}>
            {/* analytics-exempt */}
            Dismiss
          </button>
        </div>
      ))}
      {applying && (
        <StatusChangeConfirmModal
          itemTitle={item.title}
          targetStatus={applying.targetStatus}
          recommendation={applying.recommendation}
          onConfirm={() => handleApply(applying)}
          onCancel={() => setApplying(null)}
        />
      )}
    </section>
  );
}
