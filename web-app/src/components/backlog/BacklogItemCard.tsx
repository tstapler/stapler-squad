"use client";
// +feature: backlog:item-card

import { memo, useCallback, useEffect, useRef, useState } from "react";
// lucide-react (this repo's pinned v1.14) ships no brand "Github" glyph —
// CircleDot is the closest available icon to GitHub's own issue-tracker
// mark and is used here instead (plan.md's snippet assumed `Github` exists;
// it doesn't in the installed version).
import { CircleDot } from "lucide-react";
import type { BacklogItem, BacklogItemStatus, ClaimedElsewhere } from "@/lib/hooks/useBacklogService";
import { isAcSatisfied } from "@/lib/backlog/acStatus";
import type { StuckBacklogItem, StuckReason } from "@/gen/session/v1/backlog_pb";
import { getStatusLabel } from "@/lib/backlog/status";
import { buildExternalRefLabels, getSourceBadgeConfig } from "@/lib/backlog/sourceBadge";
import { getPrimaryCardAction } from "@/lib/backlog/itemActions";
import { BlockerChip } from "./BlockerChip";
import { DependencyChip } from "./DependencyChip";
import { DuplicatePendingBadge } from "./DuplicatePendingBadge";
import { EpicBadge } from "./EpicBadge";
import { IntegrationCheckBadge } from "./IntegrationCheckBadge";
import { ClaimChip } from "./ClaimChip";
import { TriageLoadingIndicator } from "./TriageLoadingIndicator";
import { safeExternalHref } from "./externalRef";
import * as styles from "./BacklogItemCard.css";

interface BacklogItemCardProps {
  item: BacklogItem;
  onAction: (action: string, itemId: string) => void;
  onClick: (itemId: string) => void;
  /** The action key currently in flight for this card, or null when idle. */
  pendingAction?: string | null;
  /**
   * Epic 6.4 (backlog-event-driven-updates): force the "just changed" flash
   * even though this exact card instance just (re)mounted. Used by
   * BacklogBoard.tsx when a live status change moves an item into a new
   * column — the card is a *fresh* mount there (different column/parent),
   * so this component's own `item.liveVersion` before/after comparison
   * below can never detect the change on its own (there is no "before").
   * BacklogBoard tracks the column transition itself and flips this on for
   * a bounded window so the destination-column entry still reads as part
   * of the same "just changed" event (ux.md §7 AC #8).
   */
  forceJustChanged?: boolean;
  /**
   * This item's entry from useStuckBacklogItems()'s open list, or undefined
   * when the item isn't currently flagged stuck. Resolved once at the board
   * page level (not per-card) and passed down — see board/page.tsx.
   */
  stuckItem?: StuckBacklogItem;
  /**
   * Every OTHER currently-open StuckReason for this item beyond `stuckItem`
   * itself, from BacklogBoard's `summarizeStuckItemGroup` call (a backlog
   * item can have several simultaneous open StuckBacklogItem rows —
   * BUG-105). Threaded straight through to BlockerChip's "+N more" indicator.
   */
  otherStuckReasons?: StuckReason[];
  /**
   * Claim another host holds on this item's externalUrl, from the board's single
   * ListForeignClaims call. Undefined renders no chip.
   */
  claim?: ClaimedElsewhere;
}

// The bare externalId is only an issue number, so repo-qualify it from the URL
// (stapler-mcp#22 vs stapler-squad#22); unparseable URLs keep the bare "#N".
export function ProvenanceBadge({ externalUrl, externalId, pluginId }: { externalUrl: string; externalId: string; pluginId?: string }) {
  const source = getSourceBadgeConfig(pluginId);
  const { fullRef, shortRef } = buildExternalRefLabels(pluginId, externalUrl, externalId);
  const href = safeExternalHref(externalUrl);
  if (!href) {
    return (
      <span className={styles.provenanceBadge} title={fullRef} data-action-button="true">
        <CircleDot aria-hidden="true" size={12} />
        {shortRef}
      </span>
    );
  }
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className={styles.provenanceBadge}
      aria-label={`Imported from ${source.label} issue ${fullRef}`}
      title={fullRef}
      data-action-button="true"
      onClick={(e) => e.stopPropagation()}
    >
      {/* analytics-exempt */}
      <CircleDot aria-hidden="true" size={12} />
      {shortRef}
    </a>
  );
}

export function AcSummary({ item }: { item: BacklogItem }) {
  if (item.acCriteria.length === 0) return null;
  const done = item.acCriteria.filter(isAcSatisfied).length;
  return (
    <span className={styles.acSummary} aria-label={`${done} of ${item.acCriteria.length} criteria done`}>
      {done}/{item.acCriteria.length} done
    </span>
  );
}

const VERDICT_BADGE_CONFIG: Partial<Record<NonNullable<BacklogItem["gateVerdict"]>, { label: string; className: string }>> = {
  PASS: { label: "✓ PASS", className: styles.verdictBadgePass },
  PARTIAL: { label: "◑ PARTIAL", className: styles.verdictBadgePartial },
  FAIL: { label: "✗ FAIL", className: styles.verdictBadgeFail },
  UNVERIFIABLE: { label: "? UNVERIFIABLE", className: styles.verdictBadgeUnverifiable },
};

// Last review result, at a glance — most useful on in_progress cards, where a
// FAIL/PARTIAL verdict that triggered rework is otherwise invisible until the
// item is opened (PENDING is left unbadged: it just means a review is running,
// not a signal worth a card badge).
export function VerdictBadge({ item }: { item: BacklogItem }) {
  if (!item.gateVerdict) return null;
  const config = VERDICT_BADGE_CONFIG[item.gateVerdict];
  if (!config) return null;
  return (
    <span className={config.className} title="Last review result">
      {config.label}
    </span>
  );
}

const PRIORITY_LABELS: Record<number, string> = {
  1: "P1",
  2: "P2",
  3: "P3",
  4: "P4",
  5: "P5",
};

// Epic 6.1 (backlog-event-driven-updates): how long the `.justChanged` flash
// class stays applied. ux.md §1 calls for "~250ms, fading" (Linear/Jira-
// style); Story 6.1.1's Given/When/Then uses the same figure.
const FLASH_DURATION_MS = 250;

export const BacklogItemCard = memo(function BacklogItemCard({
  item,
  onAction,
  onClick,
  pendingAction = null,
  forceJustChanged = false,
  stuckItem,
  otherStuckReasons,
  claim,
}: BacklogItemCardProps) {
  const actionSpec = getPrimaryCardAction(item);
  const isTriageRunning = item.triageStatus === "running";
  const isActionPending = pendingAction === actionSpec.action;
  // Transient disable reasons (spinner + "Running…"/"Triage in progress") are
  // already explained via the button label/TriageLoadingIndicator — never
  // surface the underlying domain condition's reason on top of those, even
  // if it's also unmet.
  const disabledReason =
    isTriageRunning || pendingAction !== null ? undefined : actionSpec.disabled ? actionSpec.disabledReason : undefined;
  const disabledReasonId = `${item.id}-disabled-reason`;

  // `item.liveVersion` only advances for a genuine live (non-snapshot)
  // BacklogItemEvent (see useWatchBacklogItems.ts / backlogItemsSlice.ts) —
  // never for the initial snapshot, a reconnect resync, or a forced-
  // is_snapshot replay copy (pre-mortem #4). Comparing against the
  // previously-seen value (not just "did the item prop change") is what
  // keeps a resnapshot from flashing even though the item's fields did
  // change while disconnected — and comparing to a ref instead of keying off
  // `item` reference identity means this never fires on first mount.
  const prevLiveVersionRef = useRef(item.liveVersion);
  const [justChanged, setJustChanged] = useState(false);

  useEffect(() => {
    const prev = prevLiveVersionRef.current;
    const next = item.liveVersion;
    prevLiveVersionRef.current = next;
    if (prev === undefined || next === undefined || next === prev) return;

    setJustChanged(true);
    const timer = setTimeout(() => setJustChanged(false), FLASH_DURATION_MS);
    return () => clearTimeout(timer);
  }, [item.liveVersion]);

  const handleCardClick = (e: React.MouseEvent) => {
    // Don't open detail if the action button was clicked
    if ((e.target as HTMLElement).closest("[data-action-button]")) return;
    onClick(item.id);
  };

  const handleKeyDown = (e: React.KeyboardEvent) => {
    // Ignore keydowns that bubbled up from a nested focusable child (the
    // provenance badge link, the action button) — otherwise Enter on those
    // elements both triggers their own behavior AND this card's onClick,
    // and for the badge `<a>` specifically, this handler's preventDefault()
    // stops the anchor from navigating at all.
    if (e.target !== e.currentTarget) return;
    if (e.key === "Enter" || e.key === " ") {
      e.preventDefault();
      onClick(item.id);
    }
  };

  const handleCancelTriage = useCallback(
    () => onAction("cancel_triage", item.id),
    [onAction, item.id],
  );

  const showFlash = justChanged || forceJustChanged;

  return (
    <div
      className={showFlash ? `${styles.card} ${styles.justChanged}` : styles.card}
      role="article"
      tabIndex={0}
      data-testid="backlog-item-card"
      data-item-id={item.id}
      aria-label={`Backlog item: ${item.title}`}
      onClick={handleCardClick}
      onKeyDown={handleKeyDown}
    >
      <div className={styles.cardHeader}>
        <span className={styles.title}>{item.title}</span>
        <span
          className={styles.priorityBadge}
          aria-label={`Priority: ${PRIORITY_LABELS[item.priority] ?? "P?"}`}
        >
          {PRIORITY_LABELS[item.priority] ?? "P?"}
        </span>
        <span className={styles.statusLabel} data-testid="backlog-item-card-status">
          {getStatusLabel(item.status)}
        </span>
        {item.itemType === "epic" && <EpicBadge />}
        {item.isIntegrationChild && <IntegrationCheckBadge />}
        {item.duplicatePending && <DuplicatePendingBadge duplicateRef={item.duplicateRef ?? ""} />}
      </div>

      {isTriageRunning && (
        <TriageLoadingIndicator
          elapsedSeconds={0}
          context="list"
          onCancel={pendingAction !== null ? () => {} : handleCancelTriage}
          compact
        />
      )}

      <div className={styles.cardFooter}>
        <span className={styles.footerLeft}>
          <AcSummary item={item} />
          <VerdictBadge item={item} />
        </span>
        {item.externalUrl && item.externalId && (
          <ProvenanceBadge externalUrl={item.externalUrl} externalId={item.externalId} pluginId={item.pluginId} />
        )}
        {claim && <ClaimChip claim={claim} />}
        <button
          className={`${styles.actionButton} ${actionSpec.isDone ? styles.actionButtonDone : ""}`}
          disabled={actionSpec.disabled || actionSpec.isDone || isTriageRunning || pendingAction !== null}
          aria-label={isActionPending ? "Running…" : isTriageRunning ? "Triage in progress" : actionSpec.label}
          aria-describedby={disabledReason ? disabledReasonId : undefined}
          title={disabledReason}
          data-action-button="true"
          data-testid={`backlog-action-${actionSpec.action}`}
          onClick={(e) => {
            e.stopPropagation();
            if (!actionSpec.disabled && !actionSpec.isDone && !isTriageRunning && pendingAction === null) {
              onAction(actionSpec.action, item.id);
            }
          }}
        >
          {/* analytics-exempt */}
          {isActionPending ? (
            <>
              <span className={styles.buttonSpinner} aria-hidden="true" />
              Running…
            </>
          ) : (
            actionSpec.label
          )}
        </button>
        {stuckItem && <BlockerChip variant="compact" item={stuckItem} otherReasons={otherStuckReasons} />}
        {item.blockedBy && item.blockedBy.length > 0 && (
          <DependencyChip deps={item.blockedBy} onItemClick={onClick} />
        )}
      </div>
      {disabledReason && (
        <span id={disabledReasonId} className={styles.disabledReason} data-testid="backlog-action-disabled-reason">
          {disabledReason}
        </span>
      )}
    </div>
  );
});
