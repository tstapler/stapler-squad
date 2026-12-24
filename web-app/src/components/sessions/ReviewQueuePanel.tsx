"use client";
// +feature: review-queue-pr-creation
// +feature: review-queue-severity-sort-filter

import { useState, useEffect, useMemo, useRef, useCallback } from "react";
import { ModalFrame, ModalHeading } from "@/components/ui/ModalFrame";
import { Link } from "@/lib/nav";
import { routes } from "@/lib/routes";
import { create } from "@bufbuild/protobuf";
import { useReviewQueueContext } from "@/lib/contexts/ReviewQueueContext";
import { useApprovalsContext } from "@/lib/contexts/ApprovalsContext";
import { useSessionServiceContext } from "@/lib/contexts/SessionServiceContext";
import { useReviewQueueNavigation } from "@/lib/hooks/useReviewQueueNavigation";
import { useGenerateRule } from "@/lib/hooks/useGenerateRule";
import { useFocusRestoreOnRemoval } from "@/lib/hooks/useFocusRestoreOnRemoval";
import { GroupingStrategy, GroupingStrategyLabels, groupSessions } from "@/lib/grouping/strategies";
import { parseGitHubRef } from "@/lib/github/urlParser";
import { useGitHubEnterpriseHosts } from "@/lib/hooks/useGitHubEnterpriseHosts";
import { useSessionMultiPR } from "@/lib/features/sessionMultiPr";
import { useAnalytics } from "@/lib/analytics";
import type { AnalyticsEvent } from "@/lib/analytics/types";
import { reviewItemHasOpenPr, reviewItemPr } from "@/lib/pr/reviewItemPr";
import { ReviewQueueBadge } from "./ReviewQueueBadge";
import { SuggestedRuleCard } from "./SuggestedRuleCard";
import { CreatePullRequestModal } from "./CreatePullRequestModal";
import type { ReviewItem, Session} from "@/gen/session/v1/types_pb";
import { Priority, AttentionReason, WorkingState, SuggestionSource, SessionSchema } from "@/gen/session/v1/types_pb";
import { deriveWorkingState } from "@/lib/utils/deriveWorkingState";
import type { EscalationCategory } from "@/lib/sessions/escalationCategory";
import { riskLevelRank } from "@/lib/sessions/riskLevel";
import type { QueueDensityMode } from "@/lib/features/reviewQueueFlags";
import { DenseQueueAnnouncements, DenseQueueBody } from "./queue/DenseQueueBody";
import { ReviewQueueRow } from "./queue/ReviewQueueRow";
import { attentionSummary, needsDecision, needsDecisionCount, orderNeedsFirst } from "./queue/queueCounting";
import { useRovingRows } from "./queue/useRovingRows";
import { QueueDecisionNote } from "./queue/QueueDecisionActions";
import { QueueDenseHeader } from "./queue/QueueDenseHeader";
import { QueueFilterShell } from "./queue/QueueFilterSheet";
import { useInlineRowActions } from "./queue/useInlineRowActions";
import { denseEmptyNote, denseItemActions, densePanel } from "./queue/QueueChrome.css";
import { useQueueWriteGate } from "./queue/useQueueWriteGate";
import { decisionKey } from "./queue/useDecisionRunner";
import { selectRowFields } from "./queue/reviewRowFields";
import type { WriteGate } from "./queue/queueFeedback";
import { useQueueDecisions } from "./queue/useQueueDecisions";
import {
  REVIEW_GROUPING_STRATEGIES,
  SEVERITY_FILTER_VALUES,
  UNRECORDED_SEVERITY,
  severityFilterKey,
  useQueueFilters,
  type SortField,
} from "./queue/useQueueFilters";
import { SeverityBadge, getRiskLevelInfo } from "./SeverityBadge";
import {
  panel,
  header,
  titleRow,
  title,
  count,
  refreshButton,
  stats,
  stat,
  filters,
  filterGroup,
  filterLabel,
  filterButtons,
  filterButton,
  filterButtonActive,
  filterButtonExcluded,
  items as itemsClass,
  item,
  itemClickable,
  currentItem,
  itemActions,
  itemHeader,
  itemTitle,
  itemBody,
  itemContext,
  escalationReasonText,
  commandPreview,
  expiredBadge,
  itemPattern,
  sessionDetails,
  detailRow,
  detailLabel,
  detailValue,
  tags,
  tag,
  itemFooter,
  itemAge,
  diffStats,
  diffAdded,
  diffRemoved,
  loading as loadingClass,
  empty as emptyClass,
  error as errorClass,
  emptySubtext,
  completionState,
  completionIcon,
  retryButton,
  visuallyHidden,
  oldestCallout,
  newItemsBanner,
  filterToggleRow,
  filterToggle,
  filterToggleActive,
  filterClear,
  autoAdvanceToggle,
  savedIndicator,
  ruleModalContent,
  divergedBadge,
  searchInput,
  sortRow,
  sortSelect,
  groupSection,
  groupHeading,
  stalenessIndicator,
  stalenessRetry,
  autoResolvedItem,
  autoResolvedBanner,
  autoResolvedBannerLink,
  rowsPassthrough,
} from "./ReviewQueuePanel.css";
import { Button } from "@/components/ui";
import { CollapsibleSection } from "@/components/ui/Collapsible";

interface ReviewQueuePanelProps {
  onSessionClick?: (sessionId: string) => void;
  onSkipSession?: (sessionId: string) => Promise<void>;
  autoRefresh?: boolean;
  refreshInterval?: number;
  onItemsChange?: (items: ReviewItem[]) => void; // Callback to expose queue items for navigation
  onAcknowledged?: (sessionId: string) => void; // Notifies parent when a session is acknowledged (for auto-advance)
  autoAdvance?: boolean;
  onAutoAdvanceChange?: (value: boolean) => void;
  writeGate?: WriteGate; // dense: the page-level gate, so the list and the detail agree; computed locally when absent
  density?: QueueDensityMode; // "dense" renders ReviewQueueRow (review_queue_dense_layout)
  denseChrome?: { lanes?: React.ReactNode; onShowShortcuts?: () => void; sequenceTotal?: number }; // dense only: lane chips under the strip, the overflow menu's help entry
}

/**
 * ReviewQueuePanel displays all sessions that need user attention.
 *
 * Shows items sorted by priority with filtering capabilities.
 * Uses hybrid push/poll strategy for real-time updates:
 * - WebSocket push notifications for immediate session status changes
 * - 30-second fallback polling to catch any missed events
 *
 * @example
 * ```tsx
 * <ReviewQueuePanel
 *   onSessionClick={(id) => navigateToSession(id)}
 *   autoRefresh={true}
 *   refreshInterval={5000}
 * />
 * ```
 */

function reviewQueueEvent(name: string, labels?: Record<string, string>): AnalyticsEvent {
  return { name, category: "user_action", component: "ReviewQueuePanel", labels };
}

// Category -> emoji prefix for the escalation reason line (WCAG 1.4.1 — not color-only).
// No "secret-scan" entry: that category never reaches a ReviewItem (requirements.md
// out-of-scope note). An unrecognized/missing category falls through to no emoji via `?? ""`.
const ESCALATION_REASON_EMOJI: Partial<Record<EscalationCategory, string>> = {
  "no-match": "❓",
  "explicit-rule": "🛑",
  "domain-age": "🌐",
  "unclassifiable": "⚙️",
  "unexpected": "⚠️",
};

// Which EscalationCategory values (PR #315) disqualify the Create Rule button — a Record,
// not a Set, so TypeScript forces every member of the union to be listed here; adding a 6th
// category to EscalationCategory (web-app/src/lib/sessions/escalationCategory.ts, which mirrors
// pkg/classifier/escalation.go) without updating this map is a compile error, not a silent
// fail-open drift. An orphaned pre-deploy approval (escalation_reason_category key entirely
// absent because it predates this field) and any wholly unrecognized string are both treated as
// eligible (fail-open by design) — see backlog 5fb93d9d.
const CREATE_RULE_INELIGIBLE_CATEGORIES: Record<EscalationCategory, boolean> = {
  "no-match": false,
  "explicit-rule": true,
  "domain-age": true,
  "secret-scan": true,
  "unclassifiable": true,
  "unexpected": true,
};

function isKnownEscalationCategory(value: string): value is EscalationCategory {
  return Object.prototype.hasOwnProperty.call(CREATE_RULE_INELIGIBLE_CATEGORIES, value);
}

export function isCreateRuleEligibleCategory(category: string | undefined): boolean {
  if (category === undefined || !isKnownEscalationCategory(category)) {
    return true;
  }
  return !CREATE_RULE_INELIGIBLE_CATEGORIES[category];
}

/** Row actions that have no other home on a phone or beside the pane: Create Rule and the PR controls. */
const rowHasExtras = (q: ReviewItem) => q.reason === AttentionReason.TASK_COMPLETE || (!!q.metadata?.["pending_approval_id"] && !!q.metadata?.["tool_input_command"] && isCreateRuleEligibleCategory(q.metadata?.["escalation_reason_category"]));

// Groups one tier's items via groupSessions() (the same grouping engine SessionList uses) by
// bridging each ReviewItem to a minimal Session — shared by both the "Needs a decision" and
// "Informational" tiers (Task 3.2.1a/b) so grouping isn't a parallel implementation per tier.
function groupTierItems(
  tierItems: ReviewItem[],
  groupingStrategy: GroupingStrategy,
  sessionByItemId: Map<string, Session>
): { groupKey: string; displayName: string; items: ReviewItem[] }[] | null {
  if (groupingStrategy === GroupingStrategy.None) return null;
  const sessions = tierItems.map((it) => sessionByItemId.get(it.sessionId) ?? reviewItemToSession(it));
  const groups = groupSessions(sessions, groupingStrategy);
  const bySessionId = new Map(tierItems.map((it) => [it.sessionId, it]));
  return groups
    .map((g) => ({
      groupKey: g.groupKey,
      displayName: g.displayName,
      items: g.sessions.map((s) => bySessionId.get(s.id)).filter((it): it is ReviewItem => !!it),
    }))
    .filter((g) => g.items.length > 0);
}

// Minimal Session shape for groupSessions() — only the fields grouping strategies read.
function reviewItemToSession(item: ReviewItem): Session {
  return create(SessionSchema, {
    id: item.sessionId,
    title: item.sessionName,
    path: item.path,
    branch: item.branch,
    status: item.status,
    program: item.program,
    tags: item.tags,
    category: item.category,
  });
}

export function ReviewQueuePanel({
  onSessionClick,
  onSkipSession,
  autoRefresh = true,
  refreshInterval = 5000,
  onItemsChange,
  onAcknowledged,
  autoAdvance,
  onAutoAdvanceChange,
  density = "legacy",
  writeGate: sharedWriteGate,
  denseChrome,
}: ReviewQueuePanelProps) {
  // Epic 2.4: Create PR modal state — holds the sessionId whose modal is open (null = closed),
  // mirroring SessionActionsOverflow.tsx's isCreatePrOpen/createPrTriggerRef pattern (Epic 2.3)
  // so both entry points open the identical shared CreatePullRequestModal (ux.md Surface 1 & 2).
  const [isCreatePrOpen, setIsCreatePrOpen] = useState<string | null>(null);
  const createPrTriggerRef = useRef<HTMLElement | null>(null);
  const { draftPullRequest, createPullRequest, sessions: liveSessions } = useSessionServiceContext();
  const multiPrUi = useSessionMultiPR();
  // ReviewItem carries only a PR URL, not the originating host, so recognize
  // any configured GHE host when parsing it (same source as GitHubEnterpriseURLDetector).
  const { hosts: enterpriseHosts } = useGitHubEnterpriseHosts();

  // Epic 4: Create Rule modal state
  // activeRuleItemId tracks which item's "Create Rule" modal is currently open.
  const [activeRuleItemId, setActiveRuleItemId] = useState<string | null>(null);
  const [ruleSaved, setRuleSaved] = useState(false);
  const { suggestions, loading: ruleLoading, error: ruleError, generate: generateRule, clear: clearRule } = useGenerateRule();
  const { track } = useAnalytics();
  const [isFiltersOpen, setIsFiltersOpen] = useState(false);
  // Track whether queue ever had items so we can show "all done" vs generic empty state
  const [hadItems, setHadItems] = useState(false);

  // Live region announcement text for screen readers
  const [liveAnnouncement, setLiveAnnouncement] = useState('');
  // Prevent announcement on initial mount
  const hasMountedRef = useRef(false);
  // "Saved" flash for auto-advance toggle
  const [autoAdvanceSaved, setAutoAdvanceSaved] = useState(false);

  const {
    items: allItems,
    totalItems,
    loading,
    error,
    lastUpdatedAt,
    byPriority,
    byReason,
    averageAgeSeconds,
    oldestAgeSeconds,
    refresh,
    acknowledgeSession,
    acknowledgeSessions,
    autoResolvedRules,
  } = useReviewQueueContext();

  const {
    priorityFilter, priorityExcludeFilter, reasonFilter, reasonExcludeFilter,
    severityFilter, severityExcludeFilter, programFilter, programExcludeFilter,
    categoryFilter, categoryExcludeFilter, tagFilter, tagExcludeFilter,
    prFilter, divergedOnly, searchText, sortField, sortDirection, groupingStrategy,
    handleFilterByPriority, handleFilterByReason, handleFilterBySeverity,
    handleFilterByProgram, handleFilterByCategory, handleFilterByTag,
    handlePrFilterChange, handleDivergedOnlyChange, handleSearchTextChange,
    handleSortFieldChange, handleSortDirectionChange, handleGroupingStrategyChange,
    bySeverity, availablePrograms, availableCategories, availableTags,
    activeFilterCount, clearAllFilters,
  } = useQueueFilters(allItems);

  // ─── Snapshot-on-enter pattern ────────────────────────────────────────────
  // Captures the session IDs present when the user enters the queue.
  // New items arriving while reviewing appear in a banner rather than being
  // injected mid-list, preventing queue jumps during triage (Twitter-style).
  const [reviewingIdsSnapshot, setReviewingIdsSnapshot] = useState<Set<string> | null>(null);

  // Initialize snapshot when the queue first loads with items
  useEffect(() => {
    if (reviewingIdsSnapshot === null && allItems.length > 0) {
      setReviewingIdsSnapshot(new Set(allItems.map((item) => item.sessionId)));
    }
  }, [allItems, reviewingIdsSnapshot]);

  // The snapshot is never pruned on removal: a session that left and came back (STALE, then a
  // new approval) is the same row updating, not a "new" item to hide behind the banner.

  const refreshSnapshot = useCallback(() => {
    setReviewingIdsSnapshot(new Set(allItems.map((item) => item.sessionId)));
    refresh();
  }, [allItems, refresh]);
  const refreshFrom = (source: "button" | "new_items_banner") => {
    track(reviewQueueEvent("review_queue_refreshed", { source }));
    refreshSnapshot();
  };
  // ─────────────────────────────────────────────────────────────────────────

  // ─── Focus management on item removal (design/ux.md AC34) ─────────────────
  // Tracks which row (by sessionId) currently holds keyboard focus, via onFocus/
  // onBlur on each row in renderQueueItem below. When that row disappears from
  // `allItems` — including the ~5s deferred removal after a reconciliation-driven
  // auto-resolve (Surface 9) — focus moves to the row now at the same list
  // position, or the panel heading if none remain, instead of being dropped.
  // Shared with NotificationItem.tsx's NeedsDecisionSection via useFocusRestoreOnRemoval.
  const panelHeadingRef = useRef<HTMLHeadingElement>(null);
  const filterButtonRef = useRef<HTMLButtonElement>(null);
  const allItemIds = useMemo(() => allItems.map((i) => i.sessionId), [allItems]);
  const resolveReviewItemElement = useCallback(
    (id: string) => document.querySelector<HTMLElement>(`[data-testid="review-item-${id}"]`),
    []
  );
  const focusedSessionIdRef = useFocusRestoreOnRemoval(allItemIds, resolveReviewItemElement, panelHeadingRef);
  // ─────────────────────────────────────────────────────────────────────────

  // Separate working sessions from waiting sessions for count display.
  // Items with INPUT_REQUIRED or APPROVAL_PENDING reason need user action — exclude from "working" count.
  const workingCount = useMemo(
    () =>
      allItems.filter((item) => {
        const ws = deriveWorkingState(item);
        return (
          (ws === WorkingState.ACTIVE || ws === WorkingState.PROCESSING) &&
          item.reason !== AttentionReason.INPUT_REQUIRED &&
          item.reason !== AttentionReason.APPROVAL_PENDING
        );
      }).length,
    [allItems]
  );
  const stuckCount = useMemo(
    () =>
      allItems.filter(
        (item) => deriveWorkingState(item) === WorkingState.WAITING
      ).length,
    [allItems]
  );

  // Apply client-side filtering to all live items, excluding actively-working sessions
  // so the queue only shows sessions that need user attention.
  // Exception: INPUT_REQUIRED and APPROVAL_PENDING items always show — they need immediate action
  // even though deriveWorkingState maps their subStatus to WorkingState.PROCESSING.
  // The queue's ReviewItem carries no PR list; look the live session up (by id or title) for it.
  const liveSessionByItemId = useMemo(() => {
    const map = new Map<string, Session>();
    for (const s of liveSessions ?? []) {
      map.set(s.id, s);
      if (s.title && !map.has(s.title)) map.set(s.title, s);
    }
    return map;
  }, [liveSessions]);

  const allFilteredItems = useMemo(() => {
    let filtered = allItems.filter((item) => {
      const ws = deriveWorkingState(item);
      if (ws === WorkingState.ACTIVE || ws === WorkingState.PROCESSING) {
        return (
          item.reason === AttentionReason.INPUT_REQUIRED ||
          item.reason === AttentionReason.APPROVAL_PENDING
        );
      }
      return true;
    });
    if (priorityFilter.size > 0) {
      filtered = filtered.filter((item) => priorityFilter.has(item.priority));
    }
    if (priorityExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !priorityExcludeFilter.has(item.priority));
    }
    if (reasonFilter.size > 0) {
      filtered = filtered.filter((item) => reasonFilter.has(item.reason));
    }
    if (reasonExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !reasonExcludeFilter.has(item.reason));
    }
    if (severityFilter.size > 0) {
      filtered = filtered.filter((item) => severityFilter.has(severityFilterKey(item.metadata?.["risk_level"])));
    }
    if (severityExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !severityExcludeFilter.has(severityFilterKey(item.metadata?.["risk_level"])));
    }
    if (programFilter.size > 0) {
      filtered = filtered.filter((item) => programFilter.has(item.program));
    }
    if (programExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !programExcludeFilter.has(item.program));
    }
    if (categoryFilter.size > 0) {
      filtered = filtered.filter((item) => categoryFilter.has(item.category));
    }
    if (categoryExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !categoryExcludeFilter.has(item.category));
    }
    if (tagFilter.size > 0) {
      filtered = filtered.filter((item) => item.tags.some((t) => tagFilter.has(t)));
    }
    if (tagExcludeFilter.size > 0) {
      filtered = filtered.filter((item) => !item.tags.some((t) => tagExcludeFilter.has(t)));
    }
    if (prFilter !== "all") {
      const wantPr = prFilter === "has-pr";
      filtered = filtered.filter((item) => reviewItemHasOpenPr(item, liveSessionByItemId.get(item.sessionId), multiPrUi) === wantPr);
    }
    if (divergedOnly) {
      filtered = filtered.filter((item) => item.branchDivergedFromBase);
    }
    const search = searchText.trim().toLowerCase();
    if (search) {
      filtered = filtered.filter((item) =>
        [item.sessionName, item.context, item.patternName, item.branch, item.program]
          .some((field) => field?.toLowerCase().includes(search))
      );
    }

    if (sortField !== "default") {
      const dir = sortDirection === "asc" ? 1 : -1;
      filtered = [...filtered].sort((a, b) => {
        switch (sortField) {
          // ponytail: no snapshot-order-freeze needed here (unlike this file's general
          // reviewingIdsSnapshot pattern) — risk_level is captured once at approval
          // creation and never re-derived (server/services/approval_store.go), so an
          // already-visible item's severity rank cannot change mid-review. Membership in
          // `items` is still frozen to the snapshot as usual; only a genuinely new item
          // (excluded until the snapshot is manually refreshed) could shift severity order.
          case "severity":
            return (riskLevelRank(b.metadata?.["risk_level"] ?? "") - riskLevelRank(a.metadata?.["risk_level"] ?? "")) * dir;
          case "priority":
            return (a.priority - b.priority) * dir;
          case "age":
            return (Number(a.lastActivity?.seconds ?? 0) - Number(b.lastActivity?.seconds ?? 0)) * dir;
          case "diffSize":
            return (
              ((a.diffStats?.added ?? 0) + (a.diffStats?.removed ?? 0)) -
              ((b.diffStats?.added ?? 0) + (b.diffStats?.removed ?? 0))
            ) * dir;
          case "name":
            return a.sessionName.localeCompare(b.sessionName) * dir;
          default:
            return 0;
        }
      });
    }

    return filtered;
  }, [
    allItems,
    priorityFilter,
    priorityExcludeFilter,
    reasonFilter,
    reasonExcludeFilter,
    severityFilter,
    severityExcludeFilter,
    programFilter,
    programExcludeFilter,
    categoryFilter,
    categoryExcludeFilter,
    tagFilter,
    tagExcludeFilter,
    prFilter,
    liveSessionByItemId,
    multiPrUi,
    divergedOnly,
    searchText,
    sortField,
    sortDirection,
  ]);

  // Single-item skip: routes through the onSkipSession prop override when given (e.g. the
  // review page's own dismissal logic), otherwise the hook's acknowledgeSession. Shared by
  // the per-row Skip button below so the onSkipSession-or-acknowledgeSession branch isn't
  // copy-pasted at each call site.
  const skipSession = useCallback(
    (sessionId: string) =>
      Promise.resolve(onSkipSession ? onSkipSession(sessionId) : acknowledgeSession(sessionId)).then(
        () => onAcknowledged?.(sessionId)
      ),
    [onSkipSession, acknowledgeSession, onAcknowledged]
  );

  const ownWriteGate = useQueueWriteGate(!!error, lastUpdatedAt, density === "dense" && !sharedWriteGate);
  const writeGate = sharedWriteGate ?? ownWriteGate;
  // Approval actions for APPROVAL_PENDING items
  const { approve: approveRequest, deny: denyRequest } = useApprovalsContext();
  const queue = useQueueDecisions({ density, allItems, skipSession, acknowledgeSession, onAcknowledged, approveRequest, denyRequest });
  const { decisions, skipUndo, locallyResolved, runDecision, skipRows, skipDenseRow, withoutSkipped } = queue;
  const dense = density === "dense";
  const inlineActions = useInlineRowActions();

  // Items that are in the snapshot (stable ordered list for the main queue)
  const items = useMemo(() => {
    const visible = withoutSkipped(allFilteredItems);
    if (reviewingIdsSnapshot === null) return visible;
    return visible.filter((item) => reviewingIdsSnapshot.has(item.sessionId));
  }, [allFilteredItems, reviewingIdsSnapshot, withoutSkipped]);

  // New items not yet in snapshot — shown in the refresh banner
  const newItemsCount = useMemo(() => {
    if (reviewingIdsSnapshot === null) return 0;
    return allFilteredItems.filter((item) => !reviewingIdsSnapshot.has(item.sessionId)).length;
  }, [allFilteredItems, reviewingIdsSnapshot]);

  // Position of each item within the flat `items` array — used so grouped rendering can still
  // highlight the keyboard-nav "current item" at its real index.
  const indexById = useMemo(() => new Map(items.map((it, i) => [it.sessionId, i])), [items]);

  // ReviewItem -> Session conversion cache for grouping, keyed on the stable unfiltered
  // `allItems` array (only changes on queue refresh) rather than the post-filter/sort `items`
  // array (changes on every keystroke/filter toggle). Avoids rebuilding protobuf Session
  // messages for the whole queue on every search keystroke when grouping is enabled.
  const sessionByItemId = useMemo(() => {
    const map = new Map<string, Session>();
    for (const item of allItems) {
      map.set(item.sessionId, reviewItemToSession(item));
    }
    return map;
  }, [allItems]);

  // Resolves the ReviewItem behind isCreatePrOpen into the full-enough Session object
  // CreatePullRequestModal requires — reuses the same reviewItemToSession bridge the
  // grouping strategies already rely on above, rather than building a second lookup.
  const activePrSession = isCreatePrOpen ? sessionByItemId.get(isCreatePrOpen) : undefined;

  // Task 3.2.1a: partition `items` (post-filter, pre-groupingStrategy) into the
  // always-expanded "Needs a decision" tier and the collapsed-by-default "Informational"
  // tier, ahead of the existing groupingStrategy — which still applies *within* each tier
  // when selected (design/ux.md Surface 6/7), not instead of the tiering.
  const needsDecisionItems = useMemo(
    () => items.filter(needsDecision),
    [items]
  );
  const informationalItems = useMemo(
    () => items.filter((it) => !needsDecision(it)),
    [items]
  );

  // Dense layout: with nothing to decide, the informational items are the whole list, so they open by
  // default instead of leaving a blank void above a collapsed header.
  const informationalOpenByDefault = dense && needsDecisionItems.length === 0;

  // The unfiltered "needs a decision" count — over `allItems` (the pool before any of the
  // priority/reason/severity/program/category/tag/PR/diverged/search filters in
  // `allFilteredItems` apply), not `items`. Lets the empty-state logic (Task 3.2.1c)
  // distinguish "genuinely zero urgent/high/medium items" from "some exist but the active
  // filter is hiding all of them" (Product Triad Review round-4 blocker fix, ux.md AC18).
  const allNeedsDecisionCount = useMemo(
    () => needsDecisionCount(allItems),
    [allItems]
  );

  // Reuses groupSessions() (the same grouping engine SessionList uses) by bridging each
  // ReviewItem to a minimal Session — avoids building a parallel grouping implementation.
  const groupedNeedsDecisionItems = useMemo(
    () => groupTierItems(needsDecisionItems, groupingStrategy, sessionByItemId),
    [needsDecisionItems, groupingStrategy, sessionByItemId]
  );
  const groupedInformationalItems = useMemo(
    () => groupTierItems(informationalItems, groupingStrategy, sessionByItemId),
    [informationalItems, groupingStrategy, sessionByItemId]
  );

  // Items eligible for bulk skip — scoped to the "Needs a decision" tier only, never the
  // Informational tier below it (Priority.LOW): "Skip all" is meant to clear urgent/high/
  // medium items awaiting a decision, not to blanket-dismiss lower-priority informational
  // items a user hasn't chosen to act on. Approval requests are further excluded because
  // they need an explicit Approve/Deny decision, not a blanket dismissal (mirrors the
  // single-item Skip button's own exclusion below).
  const skippableItems = useMemo(
    () => needsDecisionItems.filter((it) => !it.metadata?.["pending_approval_id"]),
    [needsDecisionItems]
  );
  const [isBulkSkipping, setIsBulkSkipping] = useState(false);

  const handleSkipAllVisible = useCallback(async () => {
    if (skippableItems.length === 0 || isBulkSkipping) return;
    const count = skippableItems.length;
    if (!window.confirm(`Skip all ${count} visible item${count === 1 ? "" : "s"}? This removes ${count === 1 ? "it" : "them"} from the review queue.`)) {
      return;
    }
    if (dense) {
      // One batch with one Undo; partial failures come back as a single "N could not be skipped".
      skipRows(skippableItems);
      return;
    }
    setIsBulkSkipping(true);
    try {
      if (onSkipSession) {
        // No hook-level bulk primitive exists for the prop-override path — fan out the
        // override individually, but only report success for items that actually resolved.
        const results = await Promise.allSettled(
          skippableItems.map((it) => onSkipSession(it.sessionId))
        );
        results.forEach((result, i) => {
          if (result.status === "fulfilled") {
            onAcknowledged?.(skippableItems[i].sessionId);
          }
        });
      } else {
        // Single bulk RPC call — failures are collected instead of dispatching the queue's
        // global error (which would otherwise blank the whole panel on one flaky request).
        const { failed } = await acknowledgeSessions(skippableItems.map((it) => it.sessionId));
        const failedIds = new Set(failed);
        for (const it of skippableItems) {
          if (!failedIds.has(it.sessionId)) {
            onAcknowledged?.(it.sessionId);
          }
        }
      }
    } finally {
      setIsBulkSkipping(false);
    }
  }, [skippableItems, isBulkSkipping, onSkipSession, acknowledgeSessions, onAcknowledged, dense, skipRows]);

  // Acknowledge only once the decision lands: after a failure the approval is still pending,
  // so its item must stay.
  const acknowledgeOnSuccess = useCallback(
    (decision: Promise<void>, sessionId: string) => {
      void decision.then(
        () => {
          acknowledgeSession(sessionId);
          onAcknowledged?.(sessionId);
        },
        (err: unknown) => console.error("[ReviewQueuePanel] failed to resolve approval:", err)
      );
    },
    [acknowledgeSession, onAcknowledged]
  );

  const roving = useRovingRows(useMemo(() => items.map((i) => i.sessionId), [items]), { enabled: density === "dense", total: denseChrome?.sequenceTotal, actedOnHere: (id) => skipUndo.hiddenIds.has(id) || locallyResolved.current.has(id) });
  // Keyboard navigation
  const { currentIndex, goToNext, goToPrevious } = useReviewQueueNavigation({
    items,
    onNavigate: (item, index) => {
      // Navigate to the selected session
      onSessionClick?.(item.sessionId);
    },
    enableKeyboardShortcuts: density !== "dense", // dense: the page owns [ and ] over the one sequence
  });

  // Notify parent component when queue items change (for navigation)
  useEffect(() => {
    if (onItemsChange) {
      // Stepping and auto-advance walk what needs a decision before the informational tail.
      onItemsChange(orderNeedsFirst(items));
    }
  }, [items, onItemsChange]);

  // Track if queue ever had items (for "all done" vs generic empty state)
  useEffect(() => {
    if (items.length > 0) {
      setHadItems(true);
    }
  }, [items.length]);

  const attentionText = useMemo(() => attentionSummary(items), [items]);
  // Update live announcement for screen readers when queue changes
  useEffect(() => {
    if (loading) return;
    if (!hasMountedRef.current) {
      hasMountedRef.current = true;
      return; // Skip announcement on initial mount
    }
    if (items.length === 0 && hadItems) {
      setLiveAnnouncement('Queue cleared. All items reviewed.');
    } else if (items.length > 0) {
      setLiveAnnouncement(`${attentionText}.`);
    }
  }, [items.length, attentionText, hadItems, loading]);

  // Format duration in seconds (e.g., averageAgeSeconds, oldestAgeSeconds)
  const formatDuration = (durationSeconds: bigint): string => {
    const duration = Number(durationSeconds);
    if (duration < 0 || duration > 31_536_000) return "Unknown"; // Cap at 1 year; guards clock skew / unit mismatch
    if (duration < 60) return `${duration}s`;
    if (duration < 3600) return `${Math.floor(duration / 60)}m`;
    if (duration < 86400) return `${Math.floor(duration / 3600)}h`;
    return `${Math.floor(duration / 86400)}d`;
  };

  // Format timestamp (seconds since epoch) as "time ago"
  const formatTimestamp = (timestampSeconds: bigint): string => {
    const timestamp = Number(timestampSeconds);
    if (timestamp === 0) return "never";

    const now = Math.floor(Date.now() / 1000);
    const age = now - timestamp;

    if (age < 0) return "in the future"; // Clock skew protection
    if (age < 60) return `${age}s`;
    if (age < 3600) return `${Math.floor(age / 60)}m`;
    if (age < 86400) return `${Math.floor(age / 3600)}h`;
    return `${Math.floor(age / 86400)}d`;
  };

  const getPriorityLabel = (priority: Priority): string => {
    switch (priority) {
      case Priority.URGENT:
        return "Urgent";
      case Priority.HIGH:
        return "High";
      case Priority.MEDIUM:
        return "Medium";
      case Priority.LOW:
        return "Low";
      default:
        return "All";
    }
  };

  const getReasonLabel = (reason: AttentionReason): string => {
    switch (reason) {
      case AttentionReason.APPROVAL_PENDING:
        return "Approval";
      case AttentionReason.INPUT_REQUIRED:
        return "Input";
      case AttentionReason.ERROR_STATE:
        return "Error";
      case AttentionReason.IDLE_TIMEOUT:
      case AttentionReason.IDLE:
        return "Idle";
      case AttentionReason.TASK_COMPLETE:
        return "Complete";
      case AttentionReason.STALE:
        return "Stale";
      case AttentionReason.WAITING_FOR_USER:
        return "Waiting";
      case AttentionReason.TESTS_FAILING:
        return "Tests Failing";
      default:
        return "All";
    }
  };

  const summaryCount = useMemo(() => {
    const parts: string[] = [];
    const reasonFormatters: [AttentionReason, (n: number) => string][] = [
      [AttentionReason.APPROVAL_PENDING, (n) => `${n} approval${n !== 1 ? "s" : ""}`],
      [AttentionReason.INPUT_REQUIRED, (n) => `${n} input${n !== 1 ? "s" : ""} needed`],
      [AttentionReason.ERROR_STATE, (n) => `${n} error${n !== 1 ? "s" : ""}`],
      [AttentionReason.IDLE_TIMEOUT, (n) => `${n} timed out`],
      [AttentionReason.IDLE, (n) => `${n} idle`],
      [AttentionReason.STALE, (n) => `${n} stale`],
      [AttentionReason.TASK_COMPLETE, (n) => `${n} complete`],
      [AttentionReason.WAITING_FOR_USER, (n) => `${n} waiting`],
      [AttentionReason.TESTS_FAILING, (n) => `${n} test${n !== 1 ? "s" : ""} failing`],
    ];
    for (const [reason, format] of reasonFormatters) {
      const n = byReason.get(reason) ?? 0;
      if (n > 0) parts.push(format(n));
    }
    return parts.join(", ");
  }, [byReason]);

  const activeFilterLabel = activeFilterCount > 0 ? `Filter (${activeFilterCount})` : "Filter";

  const hasActiveFilter = activeFilterCount > 0;

  const renderItemActions = (queueItem: ReviewItem, isAutoResolved: boolean, autoResolvedRuleName?: string, approvalId?: string) => {
    const phase = decisions.phaseFor(decisionKey(queueItem.sessionId, approvalId));
    const decisionBlocked = dense && (writeGate.blocked || phase.phase === "pending" || phase.phase === "sent" || phase.phase === "handled");
    // aria-disabled keeps the button focusable so the reason in the note below is reachable by keyboard.
    const blockedAttrs = { ...(dense ? { "data-decision": "" } : {}), ...(decisionBlocked ? { "aria-disabled": true as const, "aria-describedby": `row-decision-note-${queueItem.sessionId}` } : {}) };
    return (
      <>
      <div className={dense ? denseItemActions : itemActions} style={dense ? undefined : { display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
        {approvalId && (
          <>
            <Button
              intent="primary"
              size="lg"
              disabled={isAutoResolved}
              {...blockedAttrs}
              onClick={(e) => {
                e.stopPropagation();
                if (decisionBlocked) return;
                if (dense) runDecision(queueItem.sessionId, approvalId, "approve");
                else acknowledgeOnSuccess(approveRequest(approvalId), queueItem.sessionId);
              }}
              title={isAutoResolved ? `Auto-resolved by rule: ${autoResolvedRuleName} — no action needed` : "Approve this tool-use request"}
              aria-label="Approve"
              data-testid={`approve-${queueItem.sessionId}`}
            >
              ✓ Approve
            </Button>
            <Button
              intent="danger"
              size="lg"
              disabled={isAutoResolved}
              {...blockedAttrs}
              onClick={(e) => {
                e.stopPropagation();
                if (decisionBlocked) return;
                if (dense) runDecision(queueItem.sessionId, approvalId, "deny");
                else acknowledgeOnSuccess(denyRequest(approvalId), queueItem.sessionId);
              }}
              title={isAutoResolved ? `Auto-resolved by rule: ${autoResolvedRuleName} — no action needed` : "Deny this tool-use request"}
              aria-label="Deny"
              data-testid={`deny-${queueItem.sessionId}`}
            >
              ✗ Deny
            </Button>
            {queueItem.metadata?.["tool_input_command"] &&
              isCreateRuleEligibleCategory(queueItem.metadata?.["escalation_reason_category"]) && (
              <Button
                intent="secondary"
                size="md"
                disabled={isAutoResolved}
                onClick={(e) => {
                  e.stopPropagation();
                  setRuleSaved(false);
                  setActiveRuleItemId(queueItem.sessionId);
                  void generateRule({
                    source: SuggestionSource.COMMAND_SAMPLE,
                    commandSample: queueItem.metadata["tool_input_command"] ?? "",
                    toolNameFilter: queueItem.metadata?.["tool_name"] ?? "",
                  });
                }}
                title="Generate an auto-approval rule from this command"
                aria-label="Create Rule"
                data-testid={`create-rule-${queueItem.sessionId}`}
              >
                {dense ? "✦ Rule" : "✦ Create Rule"}
              </Button>
            )}
          </>
        )}
        {/* Skip button: only shown for non-approval items.
            Approval items already have explicit ✓ Approve / ✗ Deny buttons above. */}
        {!queueItem.metadata?.["pending_approval_id"] && (
          <Button
            intent="ghost"
            size="md"
            data-decision={dense ? "" : undefined}
            onClick={(e) => {
              e.stopPropagation();
              if (dense) skipDenseRow(queueItem, items);
              else void skipSession(queueItem.sessionId);
            }}
            title="Acknowledge session (remove from queue)"
            aria-label="Acknowledge session"
            data-testid={`acknowledge-${queueItem.sessionId}`}
          >
            ⏭ Skip
          </Button>
        )}
        {/* Epic 2.4: Create PR trigger — same 3-state machine as SessionActionsOverflow.tsx's
            (ux.md Surface 1 & 2): State A (enabled, opens CreatePullRequestModal), State B
            (disabled, no commits ahead), State C (existing PR — link, never reopens the modal). */}
        {queueItem.reason === AttentionReason.TASK_COMPLETE && (() => {
          const hasCommitsAhead = queueItem.hasCommitsAhead;
          const itemPr = reviewItemPr(queueItem, liveSessionByItemId.get(queueItem.sessionId), multiPrUi);
          const prNumber = itemPr ? (itemPr.number ?? parseGitHubRef(itemPr.url, enterpriseHosts)?.prNumber) : undefined;
          return (
            <div style={{ display: "flex", alignItems: "center", gap: "6px", flexWrap: "wrap", justifyContent: "flex-end", minWidth: 0 }}>
              {queueItem.branchDivergedFromBase && (
                <span className={divergedBadge}>
                  ⚠ Diverged from main
                </span>
              )}
              {itemPr ? (
                <a
                  href={itemPr.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  onClick={(e) => { e.stopPropagation(); track(reviewQueueEvent("review_queue_pr_link_opened")); }}
                  aria-label={prNumber ? `PR #${prNumber}: ${queueItem.sessionName}` : `View PR: ${queueItem.sessionName}`}
                  data-testid="github-pr-link"
                >
                  {prNumber ? `✅ View PR #${prNumber}` : "✅ View PR"}
                </a>
              ) : (
                <Button
                  intent="primary"
                  size="md"
                  disabled={!hasCommitsAhead}
                  onClick={(e) => {
                    e.stopPropagation();
                    createPrTriggerRef.current = e.currentTarget;
                    setIsCreatePrOpen(queueItem.sessionId);
                  }}
                  title={hasCommitsAhead ? "Create a pull request for this session" : "No commits ahead of main yet"}
                  aria-label="Create PR"
                  data-testid={`create-pr-trigger-${queueItem.sessionId}`}
                >
                  🔀 Create PR
                </Button>
              )}
            </div>
          );
        })()}
      </div>
      {dense && approvalId && selectRowFields(queueItem, Date.now()).ask.text.endsWith("…") && (
        <p role="note" data-decision="" data-testid={`row-ask-truncated-${queueItem.sessionId}`}>Command cut off. Open the session to read all of it before approving.</p>
      )}
      {dense && approvalId && (
        <QueueDecisionNote gate={writeGate} phase={phase} id={`row-decision-note-${queueItem.sessionId}`} onRetry={() => decisions.retry(decisionKey(queueItem.sessionId, approvalId))} rowOnly />
      )}
      </>
    );
  };

  const openFromDense = (sessionId: string) => { track(reviewQueueEvent("review_queue_item_opened")); onSessionClick?.(sessionId); };

  const renderQueueItem = (queueItem: ReviewItem, index: number) => {
    // Epic 2.3.2 / ux.md Surface 9: an item reconciled while visible is disabled
    // in place (dimmed, actions disabled, named banner) for its ~5s display
    // window rather than vanishing immediately — see useReviewQueue's
    // autoResolvedRules for the timing/removal side of this.
    const autoResolvedRuleName = autoResolvedRules[queueItem.sessionId];
    const isAutoResolved = !!autoResolvedRuleName;
    const approvalId = queueItem.metadata?.["pending_approval_id"];

    if (density === "dense") {
      return (
        <ReviewQueueRow key={queueItem.sessionId} item={queueItem}
          current={roving.activeId !== null ? roving.activeId === queueItem.sessionId : index === currentIndex}
          onOpen={() => openFromDense(queueItem.sessionId)} roving={roving.getRowProps(queueItem.sessionId)}
          autoResolvedRule={autoResolvedRuleName} focusedIdRef={focusedSessionIdRef}
          actions={inlineActions || rowHasExtras(queueItem) ? renderItemActions(queueItem, isAutoResolved, autoResolvedRuleName, approvalId) : undefined} />
      );
    }

    return (
    <ReviewQueueRow
      key={queueItem.sessionId}
      legacy
      className={`${item} ${isAutoResolved ? autoResolvedItem : ""}`}
      data-testid={index === currentIndex ? "current-item" : "review-item"}
      data-session-id={queueItem.sessionId}
      data-auto-resolved={isAutoResolved ? "true" : undefined}
      onFocus={() => { focusedSessionIdRef.current = queueItem.sessionId; }}
      onBlur={() => {
        if (focusedSessionIdRef.current === queueItem.sessionId) focusedSessionIdRef.current = null;
      }}
    >
      <div
        className={`${itemClickable} ${index === currentIndex ? currentItem : ""}`}
        onClick={() => { track(reviewQueueEvent("review_queue_item_opened")); onSessionClick?.(queueItem.sessionId); }}
        onKeyDown={(e) => {
          if (e.key === 'Enter' || e.key === ' ') {
            e.preventDefault();
            onSessionClick?.(queueItem.sessionId);
          }
        }}
        role="button"
        tabIndex={0}
        data-testid={`review-item-${queueItem.sessionId}`}
        data-current={index === currentIndex ? "true" : undefined}
        aria-describedby={
          queueItem.metadata?.["pending_approval_id"]
            ? `escalation-reason-${queueItem.sessionId}`
            : undefined
        }
      >
        <div className={itemHeader}>
          <h3 className={itemTitle}>{queueItem.sessionName}</h3>
          <ReviewQueueBadge
            priority={queueItem.priority}
            reason={queueItem.reason}
            compact={true}
          />
        </div>
        <div className={itemBody}>
          <ReviewQueueBadge
            priority={queueItem.priority}
            reason={queueItem.reason}
            compact={false}
          />
          {isAutoResolved && (
            <div className={autoResolvedBanner} data-testid={`auto-resolved-banner-${queueItem.sessionId}`}>
              <span>✓ Auto-resolved by rule: {autoResolvedRuleName} — no action needed</span>
              <Link
                href={routes.rules}
                className={autoResolvedBannerLink}
                title={`View the "${autoResolvedRuleName}" rule`}
                onClick={(e) => e.stopPropagation()}
              >
                why?
              </Link>
            </div>
          )}
          {queueItem.context && !queueItem.metadata?.["pending_approval_id"] && (
            <p className={itemContext}>{queueItem.context}</p>
          )}
          {queueItem.patternName && (
            <span className={itemPattern}>
              Pattern: {queueItem.patternName}
            </span>
          )}
          {queueItem.metadata?.["pending_approval_id"] && (
            <>
              <SeverityBadge riskLevel={queueItem.metadata["risk_level"] ?? ""} compact />
              <p
                className={`${escalationReasonText}`}
                id={`escalation-reason-${queueItem.sessionId}`}
                data-testid={`escalation-reason-${queueItem.sessionId}`}
              >
                {queueItem.metadata["escalation_reason"]
                  ? `${ESCALATION_REASON_EMOJI[queueItem.metadata["escalation_reason_category"] as EscalationCategory] ?? ""} ${queueItem.metadata["escalation_reason"]}`.trim()
                  : "Reason not recorded — this request predates escalation-reason tracking."}
              </p>
              {(queueItem.metadata["tool_input_command"] || queueItem.metadata["tool_input_file"]) && (
                <pre className={commandPreview}>
                  {queueItem.metadata["tool_input_command"] || queueItem.metadata["tool_input_file"]}
                </pre>
              )}
              {queueItem.metadata["cwd"] && (
                <div className={detailRow}>
                  <span className={detailLabel}>Directory:</span>
                  <span className={detailValue}>{queueItem.metadata["cwd"]}</span>
                </div>
              )}
              {queueItem.metadata["orphaned"] === "true" && (
                <span className={expiredBadge}>Expired</span>
              )}
            </>
          )}
          {/* Session details */}
          <div className={sessionDetails}>
            <div className={detailRow}>
              <span className={detailLabel}>Program:</span>
              <span className={detailValue}>{queueItem.program}</span>
            </div>
            {queueItem.branch && (
              <div className={detailRow}>
                <span className={detailLabel}>Branch:</span>
                <span className={detailValue}>{queueItem.branch}</span>
              </div>
            )}
            <div className={detailRow}>
              <span className={detailLabel}>Path:</span>
              <span className={detailValue} title={queueItem.path}>{queueItem.path}</span>
            </div>
            {queueItem.tags && queueItem.tags.length > 0 && (
              <div className={detailRow}>
                <span className={detailLabel}>Tags:</span>
                <div className={tags}>
                  {queueItem.tags.map((t, idx) => (
                    <span key={idx} className={tag}>{t}</span>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
        <div className={itemFooter}>
          <span className={itemAge}>
            Last Activity: {formatTimestamp(queueItem.lastActivity?.seconds ?? BigInt(0))}{" "}
            ago
          </span>
          {queueItem.diffStats && (queueItem.diffStats.added > 0 || queueItem.diffStats.removed > 0) && (
            <span className={diffStats}>
              <span className={diffAdded}>+{queueItem.diffStats.added}</span>
              <span className={diffRemoved}>-{queueItem.diffStats.removed}</span>
            </span>
          )}
        </div>
      </div>
      {renderItemActions(queueItem, isAutoResolved, autoResolvedRuleName, approvalId)}
    </ReviewQueueRow>
    );
  };

  // Renders one tier's items (grouped-by-strategy or flat), shared by the "Needs a decision"
  // and "Informational" tiers (Task 3.2.1a/b) so grouping isn't reimplemented per tier.
  // Always resolves the render index via `indexById` (position within the flat, whole-queue
  // `items` array) rather than a tier-local loop index, so keyboard-nav "current item"
  // highlighting stays correct regardless of which tier an item landed in.
  // Each list gets a distinct name (tier, then group) so a screen reader's list menu is not N identical entries.
  // The same element in both layouts (box-less in legacy), so a flag flip keeps the rows' parent.
  const denseList = (rows: React.ReactNode, label: string, count: number) => (
    <div className={dense ? undefined : rowsPassthrough} role={dense ? "list" : undefined}
      aria-label={dense ? `${label}, ${count} ${count === 1 ? "item" : "items"}` : undefined}>{rows}</div>
  );

  const renderTierItems = (
    tierItems: ReviewItem[],
    grouped: ReturnType<typeof groupTierItems>,
    tierName: string,
  ) =>
    grouped ? (
      <>
        {grouped.map((group) => (
          <div key={group.groupKey} className={groupSection} data-testid={`review-group-${group.groupKey}`}>
            <h4 className={groupHeading}>
              {group.displayName} ({group.items.length})
            </h4>
            {denseList(group.items.map((queueItem) =>
              renderQueueItem(queueItem, indexById.get(queueItem.sessionId) ?? -1)
            ), `${tierName}: ${group.displayName}`, group.items.length)}
          </div>
        ))}
      </>
    ) : (
      <>
        {denseList(tierItems.map((queueItem) =>
          renderQueueItem(queueItem, indexById.get(queueItem.sessionId) ?? -1)
        ), tierName, tierItems.length)}
      </>
    );

  const renderListArea = () =>
    loading && items.length === 0 ? (
      <div className={loadingClass}>Loading review queue...</div>
    ) : allNeedsDecisionCount > 0 && needsDecisionItems.length === 0 ? (
      // Task 3.2.1c step 2 (Product Triad Review round-5 blocker fix, ux.md AC18): fires
      // whenever unfiltered urgent/high/medium items exist but the active filter has
      // hidden all of them from this tier — regardless of whether `informationalItems`
      // is also empty (e.g. a `reasonFilter` that empties the whole queue at once).
      // Takes precedence over the legacy whole-list `items.length === 0` branch below.
      <>
        <div className={groupSection} data-testid="needs-decision-hidden-by-filter">
          <h3 className={groupHeading}>Needs a decision</h3>
          <div className={emptyClass}>
            <p>
              {allNeedsDecisionCount} item{allNeedsDecisionCount === 1 ? "" : "s"} need
              {allNeedsDecisionCount === 1 ? "s" : ""} a decision, but{" "}
              {allNeedsDecisionCount === 1 ? "is" : "are"} hidden by your filter
            </p>
            <Button intent="secondary" size="md" onClick={clearAllFilters}>
              Clear filter
            </Button>
          </div>
        </div>
        {informationalItems.length > 0 && (
          <CollapsibleSection
            key={informationalOpenByDefault ? "open" : "closed"}
            sectionKey="review-queue-informational"
            title={`Informational (${informationalItems.length})`}
            defaultExpanded={informationalOpenByDefault}
          >
            {renderTierItems(informationalItems, groupedInformationalItems, "Informational")}
          </CollapsibleSection>
        )}
      </>
    ) : items.length === 0 ? (
      // Legacy whole-list empty states — now reachable only once allNeedsDecisionCount
      // is itself 0 (the branch above already caught every case where it's nonzero).
      // Copy unchanged from before Epic 3.2's tiering (Task 3.2.1c step 3).
      hasActiveFilter ? (
        <div className={emptyClass}>
          <p>No items match the current filter.</p>
          <p className={emptySubtext}>
            {totalItems} {totalItems === 1 ? "item" : "items"} in queue
          </p>
          <Button
            intent="secondary"
            size="md"
            onClick={clearAllFilters}
          >
            Clear filter
          </Button>
        </div>
      ) : hadItems ? (
        <div className={`${emptyClass} ${completionState}`}>
          <p className={completionIcon}>[✓]</p>
          <p>All done! 0 items remaining.</p>
          <p className={emptySubtext}>
            Queue cleared.
          </p>
        </div>
      ) : (
        <div className={emptyClass}>
          <p>No sessions need attention!</p>
          <p className={emptySubtext}>
            All sessions are running smoothly.
          </p>
        </div>
      )
    ) : (
      // Task 3.2.1b: normal two-tier render — "Needs a decision" always expanded,
      // "Informational" collapsed by default (reusing Collapsible.tsx, not a new
      // accordion). Reachable here means allNeedsDecisionCount === 0 whenever
      // needsDecisionItems is empty (the filter-hidden branch above already caught the
      // allNeedsDecisionCount > 0 case), so an empty tier here is the genuine "All caught
      // up" case (Surface 8), not a filter artifact.
      <>
        <div className={groupSection}>
          <h3 className={groupHeading}>Needs a decision</h3>
          {needsDecisionItems.length === 0 ? (
            dense && informationalItems.length > 0 ? (
              <p className={denseEmptyNote} data-testid="needs-decision-empty">✓ Nothing needs a decision. Informational items are below.</p>
            ) : (
              <div className={`${emptyClass} ${completionState}`} data-testid="needs-decision-empty">
                <p className={completionIcon}>✓</p>
                <p>All caught up</p>
                <p className={emptySubtext}>Nothing needs your attention right now</p>
              </div>
            )
          ) : (
            renderTierItems(needsDecisionItems, groupedNeedsDecisionItems, "Needs a decision")
          )}
        </div>
        {informationalItems.length > 0 && (
          <CollapsibleSection
            key={informationalOpenByDefault ? "open" : "closed"}
            sectionKey="review-queue-informational"
            title={`Informational (${informationalItems.length})`}
            defaultExpanded={informationalOpenByDefault}
          >
            {renderTierItems(informationalItems, groupedInformationalItems, "Informational")}
          </CollapsibleSection>
        )}
      </>
    );

  // Task 3.2.1d (AC38): only take over the whole panel when there is no last-known-good
  // data to fall back on (first-load failure). `lastUpdatedAt === null` means exactly
  // "never completed a successful fetch" — unlike `allItems.length === 0`, it doesn't
  // conflate that with "successfully fetched, legitimately empty, then a later background
  // poll failed" (round-6 UX re-check). When `error` is set but `lastUpdatedAt !== null`,
  // the queue renders normally below with a "Last updated <Xm ago> · Retry" indicator
  // instead of discarding data that's still good.
  if (error && lastUpdatedAt === null) {
    return (
      <div className={errorClass}>
        <p>Failed to load review queue: {error.message}</p>
        <Button onClick={refresh} intent="secondary" size="md">
          Retry
        </Button>
      </div>
    );
  }

  const showStalenessIndicator = !!error && lastUpdatedAt !== null;
  const stalenessLabel = lastUpdatedAt !== null
    ? formatDuration(BigInt(Math.max(0, Math.floor((Date.now() - lastUpdatedAt) / 1000))))
    : null;

  return (
    <div className={dense ? `${panel} ${densePanel}` : panel} data-testid="review-queue">
      {/* Signals the initial fetch has resolved, independent of whether the
          queue ended up empty — tests and other consumers use this to know
          when it's safe to make assertions about queue contents. */}
      {!loading && <div data-testid="review-queue-loaded" aria-hidden="true" />}
      {/* Screen reader live region for queue count changes */}
      <div aria-live="polite" aria-atomic="true" className={visuallyHidden}>
        {liveAnnouncement}
      </div>
      {dense && <DenseQueueAnnouncements roving={roving} queue={queue} />}
      {dense ? (
        <QueueDenseHeader count={needsDecisionItems.length} infoCount={informationalItems.length} oldestSeconds={oldestAgeSeconds} headingRef={panelHeadingRef}
          filter={{ count: activeFilterCount, open: isFiltersOpen, buttonRef: filterButtonRef, onOpen: () => { track(reviewQueueEvent("review_queue_filters_toggled", { open: String(!isFiltersOpen) })); setIsFiltersOpen((o) => !o); } }}
          refresh={{ failing: showStalenessIndicator, lastUpdatedAt, newCount: newItemsCount, busy: loading, onRefresh: () => refreshFrom("button"), onShowNew: () => refreshFrom("new_items_banner"),
            onRetry: () => { track(reviewQueueEvent("review_queue_refresh_retried")); refresh(); } }}
          autoAdvance={onAutoAdvanceChange ? { value: autoAdvance ?? true, onChange: onAutoAdvanceChange } : undefined}
          skipAll={skippableItems.length > 0 || isBulkSkipping ? { count: skippableItems.length, busy: isBulkSkipping, onSkipAll: handleSkipAllVisible } : null}
          onShowShortcuts={denseChrome?.onShowShortcuts} lanes={denseChrome?.lanes} />
      ) : (<>
      <div className={header}>
        <div className={titleRow}>
          <h2 className={title} ref={panelHeadingRef} tabIndex={-1}>
            Review Queue{" "}
            <span className={count} data-testid="review-queue-badge">
              {totalItems}
            </span>
          </h2>
          {onAutoAdvanceChange !== undefined && (
            <label className={autoAdvanceToggle}>
              <input
                type="checkbox"
                checked={autoAdvance ?? true}
                onChange={(e) => {
                  onAutoAdvanceChange(e.target.checked);
                  setAutoAdvanceSaved(true);
                  setTimeout(() => setAutoAdvanceSaved(false), 2000);
                }}
              />
              Auto-advance
              {autoAdvanceSaved && <span className={savedIndicator}>Saved</span>}
            </label>
          )}
          <button
            onClick={() => refreshFrom("button")}
            className={refreshButton}
            disabled={loading}
            aria-label="Refresh review queue"
          >
            {loading ? "⟳" : "↻"}
          </button>
        </div>

        {totalItems > 0 && (
          <div className={stats} data-testid="queue-statistics">
            <span className={stat} data-testid="total-items">
              {summaryCount || `${totalItems} ${totalItems === 1 ? "item" : "items"}`}
            </span>
            {(workingCount > 0 || stuckCount > 0) && (
              <span className={stat} data-testid="working-state-counts">
                {items.filter(i => deriveWorkingState(i) !== WorkingState.WAITING).length} waiting
                {workingCount > 0 && ` · ${workingCount} working`}
                {stuckCount > 0 && ` · ${stuckCount} stuck`}
              </span>
            )}
          </div>
        )}

        {/* Task 3.2.1d (AC38): a background poll/fetch failure no longer discards
            already-loaded data (see the narrowed `error && lastUpdatedAt === null`
            takeover below) — instead it surfaces here, unconditionally, so it's visible
            regardless of which content branch (hidden-by-filter, calm empty, or the
            normal two-tier list) renders below. */}
        {showStalenessIndicator && (
          <div className={stalenessIndicator} role="status" data-testid="review-queue-staleness">
            Last updated {stalenessLabel} ago ·{" "}
            <button type="button" className={stalenessRetry} onClick={() => { track(reviewQueueEvent("review_queue_refresh_retried")); refresh(); }}>
              Retry
            </button>
          </div>
        )}

        {/* Heads-up callout when oldest item is over 5 minutes old */}
        {oldestAgeSeconds > BigInt(300) && (
          <div className={oldestCallout} role="status">
            Oldest item: {formatDuration(oldestAgeSeconds)}
          </div>
        )}

        {/* New-items banner: shows when items arrive after snapshot was taken */}
        {newItemsCount > 0 && (
          <button
            className={newItemsBanner}
            onClick={() => refreshFrom("new_items_banner")}
            aria-label={`${newItemsCount} new item${newItemsCount !== 1 ? "s" : ""} added. Click to refresh the list.`}
          >
            {newItemsCount} new item{newItemsCount !== 1 ? "s" : ""} added — click to refresh
          </button>
        )}
      </div>

      {allItems.length > 0 && (
        <div className={filterToggleRow}>
          <button
            className={`${filterToggle} ${hasActiveFilter ? filterToggleActive : ""}`}
            onClick={() => { track(reviewQueueEvent("review_queue_filters_toggled", { open: String(!isFiltersOpen) })); setIsFiltersOpen((o) => !o); }}
            aria-expanded={isFiltersOpen}
            aria-controls="review-queue-filters"
          >
            {activeFilterLabel} {isFiltersOpen ? "▲" : "▼"}
          </button>
          {hasActiveFilter && (
            <button
              className={filterClear}
              onClick={() => { track(reviewQueueEvent("review_queue_filters_cleared")); clearAllFilters(); }}
              aria-label="Clear active filter"
            >
              ✕ Clear
            </button>
          )}
          {(skippableItems.length > 0 || isBulkSkipping) && (
            <Button
              intent="ghost"
              size="md"
              onClick={handleSkipAllVisible}
              disabled={isBulkSkipping || skippableItems.length === 0}
              title={`Skip every Needs a Decision item currently shown${hasActiveFilter ? " by the active filter" : ""} (excludes approval requests and Informational items)`}
              aria-label={`Skip all ${skippableItems.length} visible Needs a Decision item${skippableItems.length === 1 ? "" : "s"}`}
              data-testid="skip-all-visible"
            >
              {isBulkSkipping ? "Skipping…" : `⏭ Skip all (${skippableItems.length})`}
            </Button>
          )}
        </div>
      )}
      </>)}

      <QueueFilterShell dense={dense} open={isFiltersOpen} activeCount={activeFilterCount} onClear={() => { track(reviewQueueEvent("review_queue_filters_cleared")); clearAllFilters(); }} onClose={() => { track(reviewQueueEvent("review_queue_filters_toggled", { open: "false" })); setIsFiltersOpen(false); }} returnFocusRef={filterButtonRef}>
      {isFiltersOpen && (
        <div id="review-queue-filters" className={filters}>
          <div className={filterGroup}>
            <label className={filterLabel} htmlFor="review-queue-search">Search:</label>
            <input
              id="review-queue-search"
              type="text"
              className={searchInput}
              placeholder="Search name, context, branch, program…"
              value={searchText}
              onChange={(e) => handleSearchTextChange(e.target.value)}
              data-testid="review-queue-search"
            />
          </div>

          <div className={filterGroup}>
            <label className={filterLabel}>Priority (any):</label>
            <div className={filterButtons}>
              {[Priority.URGENT, Priority.HIGH, Priority.MEDIUM, Priority.LOW].map(
                (priority) => {
                  const priorityCount = byPriority.get(priority) ?? 0;
                  const isExcluded = priorityExcludeFilter.has(priority);
                  return (
                    <button
                      key={priority}
                      className={`${filterButton} ${priorityFilter.has(priority) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                      onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "priority" })); handleFilterByPriority(priority); }}
                      disabled={priorityCount === 0}
                      aria-pressed={priorityFilter.has(priority)}
                      title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                    >
                      {isExcluded ? "🚫 " : ""}
                      {getPriorityLabel(priority)} ({priorityCount})
                    </button>
                  );
                }
              )}
            </div>
          </div>

          <div className={filterGroup}>
            <label className={filterLabel}>Reason (any):</label>
            <div className={filterButtons}>
              {[
                AttentionReason.APPROVAL_PENDING,
                AttentionReason.INPUT_REQUIRED,
                AttentionReason.WAITING_FOR_USER,
                AttentionReason.ERROR_STATE,
                AttentionReason.TESTS_FAILING,
                AttentionReason.IDLE_TIMEOUT,
                AttentionReason.IDLE,
                AttentionReason.STALE,
                AttentionReason.TASK_COMPLETE,
              ].map((reason) => {
                const reasonCount = byReason.get(reason) ?? 0;
                // Hide TESTS_FAILING when count is 0 (detection may be disabled)
                if (reason === AttentionReason.TESTS_FAILING && reasonCount === 0) return null;
                const isExcluded = reasonExcludeFilter.has(reason);
                return (
                  <button
                    key={reason}
                    className={`${filterButton} ${reasonFilter.has(reason) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                    onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "reason" })); handleFilterByReason(reason); }}
                    disabled={reasonCount === 0}
                    aria-pressed={reasonFilter.has(reason)}
                    title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                  >
                    {isExcluded ? "🚫 " : ""}
                    {dense && reason === AttentionReason.IDLE_TIMEOUT ? "Idle timeout" : getReasonLabel(reason)} ({reasonCount})
                  </button>
                );
              })}
            </div>
          </div>

          <div className={filterGroup}>
            <label className={filterLabel}>Severity (any):</label>
            <div className={filterButtons}>
              {SEVERITY_FILTER_VALUES.map((severity) => {
                const severityCount = bySeverity.get(severity) ?? 0;
                const label = severity === UNRECORDED_SEVERITY ? "Not recorded" : getRiskLevelInfo(severity).label;
                const isExcluded = severityExcludeFilter.has(severity);
                return (
                  <button
                    key={severity}
                    className={`${filterButton} ${severityFilter.has(severity) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                    onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "severity" })); handleFilterBySeverity(severity); }}
                    disabled={severityCount === 0}
                    aria-pressed={severityFilter.has(severity)}
                    title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                  >
                    {isExcluded ? "🚫 " : ""}
                    {label} ({severityCount})
                  </button>
                );
              })}
            </div>
          </div>

          {availablePrograms.length > 0 && (
            <div className={filterGroup}>
              <label className={filterLabel}>Program (any):</label>
              <div className={filterButtons}>
                {availablePrograms.map(([program, n]) => {
                  const isExcluded = programExcludeFilter.has(program);
                  return (
                    <button
                      key={program}
                      className={`${filterButton} ${programFilter.has(program) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                      onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "program" })); handleFilterByProgram(program); }}
                      aria-pressed={programFilter.has(program)}
                      title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                    >
                      {isExcluded ? "🚫 " : ""}
                      {program} ({n})
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          {availableCategories.length > 0 && (
            <div className={filterGroup}>
              <label className={filterLabel}>Category (any):</label>
              <div className={filterButtons}>
                {availableCategories.map(([category, n]) => {
                  const isExcluded = categoryExcludeFilter.has(category);
                  return (
                    <button
                      key={category}
                      className={`${filterButton} ${categoryFilter.has(category) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                      onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "category" })); handleFilterByCategory(category); }}
                      aria-pressed={categoryFilter.has(category)}
                      title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                    >
                      {isExcluded ? "🚫 " : ""}
                      {category} ({n})
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          {availableTags.length > 0 && (
            <div className={filterGroup}>
              <label className={filterLabel}>Tags (any):</label>
              <div className={filterButtons}>
                {availableTags.map(([t, n]) => {
                  const isExcluded = tagExcludeFilter.has(t);
                  return (
                    <button
                      key={t}
                      className={`${filterButton} ${tagFilter.has(t) ? filterButtonActive : isExcluded ? filterButtonExcluded : ""}`}
                      onClick={() => { track(reviewQueueEvent("review_queue_filter_changed", { dimension: "tag" })); handleFilterByTag(t); }}
                      aria-pressed={tagFilter.has(t)}
                      title={isExcluded ? "Excluded — click to clear" : "Click to include, click again to exclude"}
                    >
                      {isExcluded ? "🚫 " : ""}
                      {t} ({n})
                    </button>
                  );
                })}
              </div>
            </div>
          )}

          <div className={filterGroup}>
            <label className={filterLabel}>Pull Request:</label>
            <div className={filterButtons}>
              {(["all", "has-pr", "no-pr"] as const).map((v) => (
                <button
                  key={v}
                  className={`${filterButton} ${prFilter === v ? filterButtonActive : ""}`}
                  onClick={() => { track(reviewQueueEvent("review_queue_pr_filter_changed", { value: v })); handlePrFilterChange(v); }}
                  aria-pressed={prFilter === v}
                >
                  {v === "all" ? "All" : v === "has-pr" ? "Has PR" : "No PR"}
                </button>
              ))}
              <button
                className={`${filterButton} ${divergedOnly ? filterButtonActive : ""}`}
                onClick={() => { track(reviewQueueEvent("review_queue_diverged_filter_toggled", { enabled: String(!divergedOnly) })); handleDivergedOnlyChange(!divergedOnly); }}
                aria-pressed={divergedOnly}
              >
                Diverged from base
              </button>
            </div>
          </div>

          <div className={filterGroup}>
            <label className={filterLabel} htmlFor="review-queue-sort">Sort by:</label>
            <div className={sortRow}>
              <select
                id="review-queue-sort"
                className={sortSelect}
                value={sortField}
                onChange={(e) => handleSortFieldChange(e.target.value as SortField)}
              >
                <option value="severity">Severity</option>
                <option value="default">Queue order</option>
                <option value="priority">Priority</option>
                <option value="age">Last activity</option>
                <option value="diffSize">Diff size</option>
                <option value="name">Name</option>
              </select>
              {sortField !== "default" && (
                <button
                  className={filterButton}
                  onClick={() => {
                    const next = sortDirection === "asc" ? "desc" : "asc";
                    track(reviewQueueEvent("review_queue_sort_direction_changed", { direction: next }));
                    handleSortDirectionChange(next);
                  }}
                  aria-label={`Sort direction: ${sortDirection === "asc" ? "ascending" : "descending"}`}
                >
                  {sortDirection === "asc" ? "↑ Asc" : "↓ Desc"}
                </button>
              )}
            </div>
          </div>

          <div className={filterGroup}>
            <label className={filterLabel} htmlFor="review-queue-group">Group by:</label>
            <select
              id="review-queue-group"
              className={sortSelect}
              value={groupingStrategy}
              onChange={(e) => handleGroupingStrategyChange(e.target.value as GroupingStrategy)}
            >
              {REVIEW_GROUPING_STRATEGIES.map((strategy) => (
                <option key={strategy} value={strategy}>
                  {GroupingStrategyLabels[strategy]}
                </option>
              ))}
            </select>
          </div>
        </div>
      )}
      </QueueFilterShell>

      <div className={itemsClass}>
        <DenseQueueBody dense={dense} items={items} currentIndex={currentIndex} roving={roving} queue={queue} gate={writeGate}
          autoResolvedRules={autoResolvedRules} onOpen={openFromDense}>
          {renderListArea()}
        </DenseQueueBody>
      </div>

      {/* Epic 2.4: shared Create Pull Request modal — same component + behavior as
          SessionActionsOverflow.tsx's entry point (ux.md Surface 1 & 2, AC7). */}
      {activePrSession && (
        <CreatePullRequestModal
          session={activePrSession}
          isOpen={!!isCreatePrOpen}
          onClose={() => setIsCreatePrOpen(null)}
          draftPullRequest={draftPullRequest}
          createPullRequest={createPullRequest}
          triggerRef={createPrTriggerRef}
        />
      )}

      {/* Epic 4: Create Rule modal */}
      {activeRuleItemId && (
        <ModalFrame
          onClose={() => {
            track(reviewQueueEvent("review_queue_create_rule_modal_closed"));
            setActiveRuleItemId(null);
            clearRule();
          }}
          size="lg"
          testIds={{ panel: "create-rule-modal" }}
        >
          <div className={ruleModalContent}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <ModalHeading style={{ margin: 0, fontSize: "1.125rem", fontWeight: 600, color: "var(--text-primary)" }}>
                Create Auto-Approval Rule
              </ModalHeading>
              <button
                style={{
                  background: "none",
                  border: "none",
                  cursor: "pointer",
                  color: "var(--text-secondary)",
                  fontSize: "1.25rem",
                  padding: "0.25rem",
                  lineHeight: 1,
                }}
                onClick={() => {
                  track(reviewQueueEvent("review_queue_create_rule_modal_closed"));
                  setActiveRuleItemId(null);
                  clearRule();
                }}
                aria-label="Close"
                data-testid="create-rule-modal-close"
              >
                ✕
              </button>
            </div>

            {ruleSaved && (
              <p
                role="status"
                style={{ margin: 0, fontSize: "0.875rem", color: "var(--success)" }}
                data-testid="rule-saved-indicator"
              >
                ✓ Rule saved
              </p>
            )}

            {ruleLoading && (
              <p
                style={{ margin: 0, fontSize: "0.875rem", color: "var(--text-secondary)", fontStyle: "italic" }}
                data-testid="create-rule-loading"
              >
                ⏳ Generating suggestion…
              </p>
            )}

            {ruleError && !ruleLoading && (
              <p role="alert" style={{ margin: 0, fontSize: "0.875rem", color: "var(--error)" }}>
                ✗ {ruleError.message}
              </p>
            )}

            {!ruleLoading && suggestions.length > 0 && (
              <SuggestedRuleCard
                suggestion={suggestions[0]}
                onAccept={() => {
                  setRuleSaved(true);
                  setActiveRuleItemId(null);
                  clearRule();
                }}
                onDiscard={() => {
                  setActiveRuleItemId(null);
                  clearRule();
                }}
              />
            )}

            {!ruleLoading && suggestions.length === 0 && !ruleError && (
              <p style={{ margin: 0, fontSize: "0.875rem", color: "var(--text-secondary)", fontStyle: "italic" }}>
                Waiting for suggestion…
              </p>
            )}
          </div>
        </ModalFrame>
      )}
    </div>
  );
}
