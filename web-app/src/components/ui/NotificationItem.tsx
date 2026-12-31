"use client";

import { Link } from "@/lib/nav";
import { useCallback, useMemo, useRef } from "react";
import { useFocusRestoreOnRemoval } from "@/lib/hooks/useFocusRestoreOnRemoval";
import { useSessionHidden } from "@/lib/hooks/useSessionHidden";
import { useFeatureFlag } from "@/lib/contexts/FeatureFlagsContext";
import { useFeatureFlagValue } from "@/lib/hooks/useFeatureFlagValue";
import { useGuidanceRow } from "@/lib/hooks/useGuidanceRow";
import { askHref } from "@/lib/guidance/askHref";
import { COPY } from "@/lib/copy/notificationCopy";
import { SAVED_ANSWERS_CHANGED } from "@/lib/hooks/useSavedAnswers";
import { useNotificationCommands } from "@/lib/contexts/notificationContexts";
import type { DeliveryView } from "@/lib/guidance/deliveryView";
import { ActionKind } from "@/gen/session/v1/notification_action_pb";
import { ActionRow } from "./notification-actions/ActionRow";
import { INLINE_ACTIONS_FLAG, STRUCTURED_QUESTION_FLAG, STRUCTURED_RENDER_SCOPE, approvalDisplay, isLocalListener } from "./notification-actions/inlineActions";
import { replyAvailability } from "@/lib/reply/replyQuestion";
import { BackgroundChip } from "./BackgroundChip";
import type { GroupedNotification} from "@/lib/utils/notificationGrouping";
import { groupNotifications } from "@/lib/utils/notificationGrouping";
import { formatRelativeTime } from "@/lib/utils/datetime";
import { targetKeyOf } from "@/lib/utils/notificationTarget";
import type { NotificationData, NotificationHistoryItem } from "@/lib/types/notification";
import { visuallyHidden } from "@/styles/a11y.css";
import {
  notificationTypeIcon,
  notificationTypeLabel,
  priorityColor,
  splitCIBlockMessage,
  isReconciledNotification,
} from "@/lib/utils/notificationMapping";
import {
  item,
  read,
  unread,
  itemHeader,
  itemTitle,
  unreadDot,
  typeIcon,
  typeLabel,
  countBadge,
  removeButton,
  itemSubtitle,
  itemContext,
  itemMessage,
  approvalDetails,
  approvalTool,
  approvalCommand,
  approvalCwd,
  itemWorkingDir,
  itemFooter,
  timestamp,
  itemActions,
  resolvedBadge,
  approveButton,
  denyButton,
  ciBlockedRow,
  ciBlockedText,
  ciBlockedLink,
  focusButton,
  viewButton,
  autoHandledSection,
  autoHandledHeader,
  autoHandledHeaderLeft,
  autoHandledBadge,
  autoHandledChevron,
  autoHandledChevronOpen,
  autoHandledList,
  autoHandledItem,
  autoHandledDecision,
  autoHandledContent,
  autoHandledTitle,
  autoHandledMeta,
  autoHandledTimestamp,
  needsDecisionSection,
  needsDecisionHeadingRow,
  needsDecisionHeading,
  stalenessIndicator,
  stalenessRetry,
  needsDecisionEmpty,
  needsDecisionEmptyIcon,
  needsDecisionEmptyText,
  needsDecisionEmptySubtext,
  needsDecisionClearFilterButton,
  list,
} from "./NotificationPanel.css";

const GENERIC_TITLES = new Set(["Claude Notification", "Notification", "Alert", "claude notification"]);

function getContextString(notification: NotificationData): string {
  const projectName = notification.sourceProject;
  const workingDirName = notification.sourceWorkingDir
    ? notification.sourceWorkingDir.split("/").pop()
    : null;
  const contextName = projectName || workingDirName;
  const parts: string[] = [];
  if (contextName) parts.push(contextName);
  if (notification.sourceApp) parts.push(`via ${notification.sourceApp}`);
  return parts.join(" ");
}

interface NotificationItemActionHooks {
  /** Refetches the history page, so INVALID can re-read descriptors. */
  onRefreshActions?: () => void;
  /** An inline action was applied: mark these records read and close their toasts. */
  onActionApplied?: (ids: string[], summary: string, targetKey: string) => void;
  /** Results this tab applied, by target key: a row that remounts in Recent shows its result, never the action again. */
  appliedHere?: Readonly<Record<string, string>>;
  /** Rows still shown in Needs you whose live record no longer waits on the operator. */
  retiredIds?: ReadonlySet<string>;
  /** Records another tab resolved, id to result: the row shows "Answered elsewhere". */
  answeredElsewhere?: Readonly<Record<string, string>>;
  /** Opens the rule builder for the Create rule confirm (desktop More menu). */
  onCreateRule?: (notification: NotificationData) => void;
}

export interface NotificationItemProps extends NotificationItemActionHooks {
  group: GroupedNotification;
  resolvedApprovals: Record<string, "allow" | "deny" | "expired">;
  pendingApprovals: Record<string, boolean>;
  blockedApprovals: Record<string, string>;
  /** Transient resolveApproval failures (not the CI-block/reconciliation-race case) — the item stays actionable and this message renders next to the still-enabled Approve/Deny buttons. */
  failedApprovals: Record<string, string>;
  resolveApproval: (
    approvalId: string,
    decision: "allow" | "deny",
    notificationIds: string | string[],
    overrideCiBlock?: boolean
  ) => void;
  /**
   * Removes the record from local history. Optional: `NeedsDecisionSection`
   * (Task 3.1.2b) omits this prop so no ✕ control renders for an unread
   * actionable item — dismissing one would silently leave the underlying
   * decision unresolved server-side. Every other caller (Recent Activity,
   * Auto-handled, NotificationPanel) still passes it unchanged.
   */
  removeFromHistory?: (id: string) => void;
  handleNotificationClick: (ids: string | string[], onView?: () => void, sessionId?: string) => void;
  /**
   * Computes the href for the "View Session" link. Defaults to the live-session
   * route (`/?session=<id>`). NotificationsPage passes a variant that falls back
   * to the durable `/sessions/summary` route when the session is no longer live.
   */
  getSessionHref?: (sessionId: string) => string;
  /** Called after handleNotificationClick fires for the Backlog/Session links (e.g. to close the panel). */
  onNavigate?: () => void;
  /**
   * Set while offline (the one connectivity source): server-mutating controls on
   * this row (Approve, Deny, Remove) are disabled and the reason is shown. Nothing
   * is queued; the controls re-enable when it clears.
   */
  offlineReason?: string;
  /**
   * False while the row is mounted but not shown (a closed tray keeps its rows): the hidden
   * check then never asks the server, so a page load does not fan out GetSession calls.
   */
  lookupHidden?: boolean;
}

/** Delivery rows after which the card has left Needs you: acknowledged, handled in the terminal, replaced, session ended. */
const RETIRING_ROWS: ReadonlySet<number> = new Set([4, 11, 12, 17]);

/** Delivery rows 8 and 9: the answer was stored for a stopped or archived session. */
const SAVED_ROWS: ReadonlySet<number> = new Set([8, 9]);

const defaultSessionHref = (sessionId: string) => `/?session=${encodeURIComponent(sessionId)}`;

// notification=<id> lets the deleted-session card show this record's own text (Task 5.3e).
const hiddenSessionHref = (sessionId: string, notificationId: string) =>
  `/?session=${encodeURIComponent(sessionId)}&tab=terminal&notification=${encodeURIComponent(notificationId)}`;

/**
 * Renders a single notification card: type label, count badge, remove button,
 * subtitle/context/message, approval-needed metadata, and the footer action
 * buttons (approve/deny — including the CI-blocked "Approve anyway" variant,
 * focus-window, and View in Backlog / View Session links).
 *
 * Shared between NotificationsPage (full history) and NotificationPanel
 * (compact dropdown) — see NotificationsPage.test.tsx for the session-link
 * fallback behavior `getSessionHref` exists to preserve.
 */
export function NotificationItem({
  group,
  resolvedApprovals,
  pendingApprovals,
  blockedApprovals,
  failedApprovals,
  resolveApproval,
  removeFromHistory,
  handleNotificationClick,
  getSessionHref = defaultSessionHref,
  onNavigate,
  offlineReason,
  lookupHidden = true,
  onRefreshActions,
  onActionApplied,
  appliedHere,
  retiredIds,
  answeredElsewhere,
  onCreateRule,
}: NotificationItemProps) {
  const notification = group.notification;
  const contextString = getContextString(notification);
  const hasSourceApp = notification.sourceApp || notification.sourceBundleId;
  // A hidden session opens read-only (Story 5.3): chip and "View output" instead of "View Session".
  const sessionHidden = useSessionHidden(notification.sessionId, lookupHidden) === true;
  const replyEnabled = useFeatureFlag("hidden_session_reply");

  // Always show the session name as the primary title so users know which
  // session generated the notification. If the stored title is a generic
  // placeholder (e.g. "Claude Notification") or absent, fall back to the
  // session name; otherwise show the specific title.
  const primaryTitle =
    notification.sessionName ||
    (notification.title && !GENERIC_TITLES.has(notification.title) ? notification.title : null) ||
    notification.sessionId ||
    "Notification";
  const subtitleText =
    notification.title && !GENERIC_TITLES.has(notification.title) && notification.title !== primaryTitle
      ? notification.title
      : null;

  const navigate = (ids: string | string[], onView?: () => void, sessionId?: string) => {
    handleNotificationClick(ids, onView, sessionId);
    onNavigate?.();
  };

  // Descriptor-driven actions (ADR-002) replace the legacy buttons when the flag is on and the
  // server sent something beyond Open; a resolved or CI-blocked approval keeps the legacy badge.
  const descriptors = notification.actions ?? [];
  const approvalKey = notification.notificationType === "approval_needed" ? notification.metadata?.approval_id : undefined;
  const legacyOnly = !!approvalKey && !!(resolvedApprovals[approvalKey] || blockedApprovals[approvalKey]);
  const hasInlineActions = descriptors.some((d) => d.kind !== ActionKind.OPEN);
  // A question mirrored to a durable row renders as the shared question card (render stage of the structured flag).
  const guidanceId = notification.metadata?.["guidance_request_id"];
  const structuredOn = useFeatureFlagValue(STRUCTURED_QUESTION_FLAG, STRUCTURED_RENDER_SCOPE, false, !!guidanceId && !legacyOnly);
  const guidanceRow = useGuidanceRow(structuredOn ? guidanceId : undefined, lookupHidden && !notification.isRead);
  const guidance = guidanceRow && (guidanceRow.questions?.length ?? 0) > 0 ? guidanceRow : undefined;
  const inlineFlag = useFeatureFlagValue(INLINE_ACTIONS_FLAG, undefined, false, (hasInlineActions || !!guidance) && !legacyOnly);
  const rowOn = inlineFlag && (hasInlineActions || !!guidance) && !legacyOnly;
  const { markAnswerHandled } = useNotificationCommands();
  // The server reopens an Unconfirmed answer and retires a settled one; history is not pushed for either.
  const lastRow = useRef<number | undefined>(undefined);
  const onDeliveryRow = useCallback(
    (view: DeliveryView | null) => {
      if (!view || view.row === lastRow.current) return;
      lastRow.current = view.row;
      if (SAVED_ROWS.has(view.row)) window.dispatchEvent(new Event(SAVED_ANSWERS_CHANGED));
      const reopened = view.needsYou && notification.isRead;
      const retired = !view.needsYou && RETIRING_ROWS.has(view.row) && !notification.isRead;
      if (reopened || retired) onRefreshActions?.();
    },
    [notification.isRead, onRefreshActions],
  );

  // One history row can stand for several pending approvals of a session (the "x20" row). Deciding it
  // decides one; the rest stay pending, so the row must not be marked read here. The server hands it on
  // to the next approval and the history refresh brings that one back.
  const stillPending = approvalKey && group.allIds.length === 1 ? Math.max(group.count - 1, 0) : 0;
  const decidedIds = stillPending > 0 ? [] : group.allIds;
  const approval = rowOn && approvalKey ? approvalDisplay(notification) : undefined;
  const targetKey = targetKeyOf(notification);

  const focusControl = hasSourceApp && notification.onFocusWindow && !sessionHidden && (
    <button className={focusButton} onClick={notification.onFocusWindow} title="Focus the source application window">{/* analytics-exempt */}
      🔗 Focus
    </button>
  );
  const openLinks = (
    <>
          {notification.metadata?.["ask_id"] && (
            <Link
              href={askHref(notification.metadata["ask_id"])}
              className={viewButton}
              onClick={() => navigate(group.allIds, undefined, notification.sessionId)}
              data-testid="notification-answer-in-review-queue"
            >
              {COPY.answerInReviewQueue}
            </Link>
          )}
          {notification.metadata?.["item_id"] && (
            <Link
              href={`/backlog?item=${encodeURIComponent(notification.metadata["item_id"])}`}
              className={viewButton}
              onClick={() => navigate(group.allIds, undefined, notification.sessionId)}
              data-testid="notification-view-backlog"
            >
              View in Backlog
            </Link>
          )}
          {!notification.metadata?.["item_id"] && notification.sessionId && (
            <>
              <Link
                href={
                  sessionHidden
                    ? hiddenSessionHref(notification.sessionId, notification.id)
                    : getSessionHref(notification.sessionId)
                }
                className={viewButton}
                onClick={() => navigate(group.allIds, notification.onView, notification.sessionId)}
                data-testid={sessionHidden ? "notification-view-output" : "notification-view-session"}
              >
                {sessionHidden ? "View output" : "View Session"}
              </Link>
              {sessionHidden && replyEnabled && replyAvailability(notification)?.kind === "replyable" && (
                <Link
                  href={`${hiddenSessionHref(notification.sessionId, notification.id)}&reply=1`}
                  className={viewButton}
                  onClick={() => navigate(group.allIds, notification.onView, notification.sessionId)}
                  data-testid="notification-reply"
                >
                  Reply
                </Link>
              )}
            </>
          )}
    </>
  );
  const legacyActions = (
    <>
          {notification.notificationType === "approval_needed" &&
            notification.metadata?.approval_id &&
            (() => {
              const approvalId = notification.metadata?.approval_id as string;
              const resolved = resolvedApprovals[approvalId];
              const isPending = !!pendingApprovals[approvalId];
              const blockedMessage = blockedApprovals[approvalId];
              const failedMessage = failedApprovals[approvalId];
              if (resolved === "allow" || resolved === "deny") {
                if (isReconciledNotification(notification)) {
                  const ruleName = notification.metadata?.["classifier_rule_name"] ?? "a rule";
                  return (
                    <span
                      className={resolvedBadge}
                      data-decision={`${resolved}-reconciled`}
                      title="Re-evaluated with current context (e.g. CI status, session idle time) at resolution time, which may have changed since this was first escalated."
                    >
                      <span aria-hidden="true">{resolved === "allow" ? "✓" : "✗"}</span> Auto-resolved by rule: {ruleName}
                    </span>
                  );
                }
                return (
                  <span className={resolvedBadge} data-decision={resolved}>
                    {resolved === "allow" ? "✓ Approved" : "✗ Denied"}
                  </span>
                );
              }
              if (resolved === "expired") return <span className={resolvedBadge} data-decision="expired">Expired</span>;
              if (blockedMessage) {
                // AC5/Story 2.2.4: visible inline explanation (not a silent no-op or
                // disabled button) plus an audited "Approve anyway" override.
                const { text: blockedText, checksUrl } = splitCIBlockMessage(blockedMessage);
                return (
                  <div className={ciBlockedRow} data-testid="ci-block-message">
                    <span className={ciBlockedText}><span aria-hidden="true">⚠️ </span>{blockedText}</span>
                    {checksUrl && (
                      <a
                        href={checksUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className={ciBlockedLink}
                        data-testid="ci-block-view-run-link"
                      >
                        View CI run
                      </a>
                    )}
                    <div className={itemActions}>
                      {/* No CI-checks URL (e.g. a reconciliation-race message) means there is
                          nothing left to "approve anyway" against — only Deny still applies. */}
                      {checksUrl && (
                        <button className={approveButton} onClick={() => resolveApproval(approvalId, "allow", decidedIds, true)} disabled={isPending || !!offlineReason} title={offlineReason ?? "Approve despite failing CI"}>{/* analytics-exempt */}
                          {isPending ? "…" : "Approve anyway"}
                        </button>
                      )}
                      <button className={denyButton} onClick={() => resolveApproval(approvalId, "deny", decidedIds)} disabled={isPending || !!offlineReason} title={offlineReason ?? "Deny this tool use"}>{/* analytics-exempt */}
                        {isPending ? "…" : "✗ Deny"}
                      </button>
                    </div>
                  </div>
                );
              }
              return (
                <>
                  {offlineReason && <span className={ciBlockedText} data-testid="row-offline-reason">{offlineReason}</span>}
                  {failedMessage && (
                    <span className={ciBlockedText} data-testid="approval-retry-message">
                      {failedMessage}
                    </span>
                  )}
                  <button className={approveButton} onClick={() => resolveApproval(approvalId, "allow", decidedIds)} disabled={isPending || !!offlineReason} title={offlineReason ?? "Approve this tool use"}>{/* analytics-exempt */}
                    {isPending ? "…" : "✓ Approve"}
                  </button>
                  <button className={denyButton} onClick={() => resolveApproval(approvalId, "deny", decidedIds)} disabled={isPending || !!offlineReason} title={offlineReason ?? "Deny this tool use"}>{/* analytics-exempt */}
                    {isPending ? "…" : "✗ Deny"}
                  </button>
                </>
              );
            })()}
      {focusControl}
      {openLinks}
    </>
  );

  return (
    <div
      key={notification.id}
      className={`${item} ${notification.isRead ? read : unread}`}
      style={{ "--priority-color": priorityColor(notification.priority) } as React.CSSProperties}
    >
      <div className={itemHeader}>
        <div className={itemTitle}>
          {!notification.isRead && <span className={unreadDot} role="img" aria-label="Unread" />}
          <span className={typeIcon} aria-hidden="true">{notificationTypeIcon(notification.notificationType)}</span>
          <strong>{primaryTitle}</strong>
          {sessionHidden && <BackgroundChip />}
          <span className={typeLabel} style={{ backgroundColor: priorityColor(notification.priority) }}>
            {notificationTypeLabel(notification.notificationType)}
          </span>
          {group.count > 1 && (
            <span className={countBadge} aria-label={`${group.count} occurrences`}>
              x{group.count}
            </span>
          )}
        </div>
        {removeFromHistory && (
          <button
            className={removeButton}
            onClick={() => !offlineReason && removeFromHistory(notification.id)}
            aria-label="Remove notification"
            aria-disabled={offlineReason ? true : undefined}
            title={offlineReason}
          >{/* analytics-exempt */}
            ✕
          </button>
        )}
      </div>

      {subtitleText && <div className={itemSubtitle}>{subtitleText}</div>}
      {contextString && <div className={itemContext}>{contextString}</div>}
      <p className={itemMessage}>{notification.message}</p>

      {notification.notificationType === "approval_needed" && notification.metadata && (
        <div className={approvalDetails}>
          {!rowOn && notification.metadata.tool_name && (
            <span className={approvalTool}>🔧 {notification.metadata.tool_name}</span>
          )}
          {!rowOn && notification.metadata.tool_input_command && (
            <code className={approvalCommand}>{notification.metadata.tool_input_command}</code>
          )}
          {!rowOn && notification.metadata.tool_input_file && !notification.metadata.tool_input_command && (
            <code className={approvalCommand}>{notification.metadata.tool_input_file}</code>
          )}
          {notification.metadata.cwd && (
            <span className={approvalCwd} title={notification.metadata.cwd}>
              📁 {notification.metadata.cwd.split("/").slice(-2).join("/")}
            </span>
          )}
        </div>
      )}

      {notification.sourceWorkingDir && (
        <div className={itemWorkingDir} title={notification.sourceWorkingDir}>
          📁 {notification.sourceWorkingDir.split("/").slice(-2).join("/")}
        </div>
      )}

      <div className={itemFooter}>
        <span className={timestamp}>{formatRelativeTime(notification.timestamp)}</span>
        <div className={itemActions}>
          {rowOn ? focusControl : legacyActions}
        </div>
      </div>
      {rowOn && (
        <ActionRow
          key={targetKey}
          needsYou={notification.isPendingDecision === true && !retiredIds?.has(notification.id)}
          rowId={notification.id}
          targetKey={targetKey}
          descriptors={descriptors}
          approval={approval}
          prNumber={notification.metadata?.["pr_number"]}
          openControl={openLinks}
          onRefresh={onRefreshActions}
          onApplied={(kind, summary) => {
            if (stillPending > 0 && (kind === ActionKind.APPROVE || kind === ActionKind.DENY)) onRefreshActions?.();
            else onActionApplied?.(group.allIds, summary, targetKey);
          }}
          remaining={stillPending}
          guidance={guidance}
          onMarkHandled={() => markAnswerHandled(group.allIds)}
          onDeliveryRow={onDeliveryRow}
          elsewhere={group.allIds.map((id) => answeredElsewhere?.[id]).find((v) => v !== undefined)}
          settledHere={appliedHere?.[targetKey]}
          onCreateRule={onCreateRule ? () => onCreateRule(notification) : undefined}
          localListener={isLocalListener()}
          disabledReason={offlineReason}
        />
      )}
    </div>
  );
}

export interface AutoHandledSectionProps {
  notifications: NotificationHistoryItem[];
  isOpen: boolean;
  onToggle: () => void;
}

/**
 * Collapsible section listing auto-handled (classifier-resolved) notifications,
 * shown below the main notification list.
 */
export function AutoHandledSection({ notifications, isOpen, onToggle }: AutoHandledSectionProps) {
  if (notifications.length === 0) return null;

  return (
    <div className={autoHandledSection}>
      <button
        className={autoHandledHeader}
        onClick={onToggle}
        aria-expanded={isOpen}
        aria-controls="auto-handled-list"
      >{/* analytics-exempt */}
        <span className={autoHandledHeaderLeft}>
          Auto-handled
          <span className={autoHandledBadge}>{notifications.length}</span>
        </span>
        <span className={`${autoHandledChevron} ${isOpen ? autoHandledChevronOpen : ""}`}>▼</span>
      </button>
      {isOpen && (
        <div id="auto-handled-list" className={autoHandledList}>
          {notifications.map((n) => {
            const decision = n.metadata?.["approval_decision"] ?? "allow";
            const ruleName = n.metadata?.["classifier_rule_name"];
            const toolName = n.metadata?.["tool_name"] ?? n.title;
            return (
              <div key={n.id} className={autoHandledItem}>
                <span className={autoHandledDecision}>
                  <span aria-hidden="true">{decision === "deny" ? "✗" : "✓"}</span>
                  <span className={visuallyHidden}>{decision === "deny" ? "Denied" : "Approved"}</span>
                </span>
                <div className={autoHandledContent}>
                  <div className={autoHandledTitle}>{toolName}</div>
                  {(n.message || ruleName) && (
                    <div className={autoHandledMeta}>
                      {n.message && <span>{n.message}</span>}
                      {ruleName && <span>· {ruleName}</span>}
                    </div>
                  )}
                </div>
                <span className={autoHandledTimestamp}>{formatRelativeTime(n.timestamp)}</span>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

export interface NeedsDecisionStaleness {
  /** "Last updated <label> ago" — already minute-rounded/formatted by the caller. */
  label: string;
  onRetry: () => void;
}

export interface NeedsDecisionSectionProps
  extends Pick<
    NotificationItemProps,
    | "resolvedApprovals"
    | "pendingApprovals"
    | "blockedApprovals"
    | "failedApprovals"
    | "resolveApproval"
    | "handleNotificationClick"
    | "getSessionHref"
  > {
  /** Already-filtered (unread + actionable) notifications to render — never the unfiltered set. */
  notifications: NotificationHistoryItem[];
  /**
   * The unread + actionable count over the *unfiltered* notification history
   * (Task 3.1.2c) — used only to distinguish "genuinely nothing needs a
   * decision" from "a filter is hiding something that does." Must never be
   * derived from `notifications.length`.
   */
  totalActionableCount: number;
  /** Resets the page's active filters. Only called from the "hidden by filter" empty state. */
  onClearFilter: () => void;
  /** Background poll/fetch-failure staleness indicator (Task 3.1.2h, AC38) — omitted when there has been no failure. */
  staleness?: NeedsDecisionStaleness;
}

/**
 * "Needs a decision" — always-expanded top tier of unread actionable
 * notifications (approval_needed/question/error/task_failed/warning). See
 * design/ux.md Surface 1 and Surface 4.
 *
 * Deliberately does not pass `removeFromHistory` to its `NotificationItem`s —
 * an item here leaves only by being resolved (Approve/Deny/Open session) or
 * by its underlying state resolving elsewhere, never via the ✕ control.
 */
export function NeedsDecisionSection({
  notifications,
  totalActionableCount,
  onClearFilter,
  resolvedApprovals,
  pendingApprovals,
  blockedApprovals,
  failedApprovals,
  resolveApproval,
  handleNotificationClick,
  getSessionHref,
  staleness,
}: NeedsDecisionSectionProps) {
  // Focus management on removal (design/ux.md AC34): when the item that held
  // keyboard focus leaves the section (resolved elsewhere or acted on),
  // move focus to the item now at the same list position, or to the
  // section heading if none remain. Mirrors ReviewQueuePanel.tsx's identical
  // pattern for the Review Queue's own needs-decision tier (Task 3.2.1's
  // Surface 9 focus handling).
  const headingRef = useRef<HTMLHeadingElement>(null);
  const notificationIds = useMemo(() => notifications.map((n) => n.id), [notifications]);
  const resolveNeedsDecisionElement = useCallback(
    (id: string) => document.querySelector<HTMLElement>(`[data-testid="needs-decision-item-${id}"]`),
    []
  );
  const focusedIdRef = useFocusRestoreOnRemoval(notificationIds, resolveNeedsDecisionElement, headingRef);

  const count = notifications.length;
  const announcement =
    count === 0 ? "" : count === 1 ? "1 item needs a decision" : `${count} items need a decision`;

  const heading = (
    <div className={needsDecisionHeadingRow}>
      <h3 className={needsDecisionHeading} ref={headingRef} tabIndex={-1} data-testid="needs-decision-heading">
        Needs a decision · {count}
      </h3>
      {staleness && (
        <span className={stalenessIndicator} role="status" data-testid="needs-decision-staleness">
          Last updated {staleness.label} ago ·{" "}
          <button type="button" className={stalenessRetry} onClick={staleness.onRetry}>{/* analytics-exempt */}
            Retry
          </button>
        </span>
      )}
    </div>
  );

  // Filter-aware empty state (Product Triad Review round-4 blocker fix):
  // never render the calm "All caught up" copy when a filter — not a lack
  // of actionable items — is what emptied the filtered list.
  if (count === 0) {
    const hiddenByFilter = totalActionableCount > 0;
    return (
      <div className={needsDecisionSection} data-testid="needs-decision-section">
        {heading}
        <div aria-live="polite" className={visuallyHidden} data-testid="needs-decision-announcement">
          {hiddenByFilter
            ? totalActionableCount === 1
              ? "1 item needs a decision, but is hidden by your filter"
              : `${totalActionableCount} items need a decision, but are hidden by your filter`
            : "All caught up"}
        </div>
        {hiddenByFilter ? (
          <div className={needsDecisionEmpty} data-testid="needs-decision-hidden-by-filter">
            <div className={needsDecisionEmptyIcon} aria-hidden="true">⚠️</div>
            <p className={needsDecisionEmptyText}>
              {totalActionableCount === 1
                ? "1 item needs a decision, but is hidden by your filter"
                : `${totalActionableCount} items need a decision, but are hidden by your filter`}
            </p>
            <button type="button" className={needsDecisionClearFilterButton} onClick={onClearFilter}>{/* analytics-exempt */}
              Clear filter
            </button>
          </div>
        ) : (
          <div className={needsDecisionEmpty} data-testid="needs-decision-empty">
            <div className={needsDecisionEmptyIcon} aria-hidden="true">✓</div>
            <p className={needsDecisionEmptyText}>All caught up</p>
            <p className={needsDecisionEmptySubtext}>Nothing needs your attention right now</p>
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={needsDecisionSection} data-testid="needs-decision-section">
      {heading}
      <div aria-live="polite" className={visuallyHidden} data-testid="needs-decision-announcement">
        {announcement}
      </div>
      <div className={list}>
        {groupNotifications(notifications).map((group) => (
          <div
            key={group.notification.id}
            data-testid={`needs-decision-item-${group.notification.id}`}
            tabIndex={-1}
            onFocus={() => {
              focusedIdRef.current = group.notification.id;
            }}
            onBlur={() => {
              if (focusedIdRef.current === group.notification.id) focusedIdRef.current = null;
            }}
          >
            <NotificationItem
              group={group}
              resolvedApprovals={resolvedApprovals}
              pendingApprovals={pendingApprovals}
              blockedApprovals={blockedApprovals}
              failedApprovals={failedApprovals}
              resolveApproval={resolveApproval}
              handleNotificationClick={handleNotificationClick}
              getSessionHref={getSessionHref}
            />
          </div>
        ))}
      </div>
    </div>
  );
}
