"use client";
// +feature: remote-host-badge

import { useRef, memo } from "react";
import { useSessionActions } from "@/lib/hooks/useSessionActions";
import { useCreationLifecycleActions } from "@/lib/hooks/useCreationLifecycleActions";
import { getFailureMessage } from "@/lib/utils/sessionFailure";
import type { Session} from "@/gen/session/v1/types_pb";
import { SessionStatus, SubStatus } from "@/gen/session/v1/types_pb";
import { Tooltip } from "../ui/Tooltip";
import type {
  SessionActionsOverflowHandle} from "./SessionActionsOverflow";
import {
  SessionActionsOverflow
} from "./SessionActionsOverflow";
import { hasLostContext, RevivedContextBadge } from "./RevivedContextBadge";
import { truncateWorkspacePath } from "@/lib/utils/truncateWorkspacePath";
import { SubStatusChip } from "./SubStatusChip";
import { SessionPullRequestBadge } from "@/components/shared/SessionPullRequestBadge";
import { openPullRequestsAnchor } from "@/lib/pr/anchor";
import { BacklogOriginBadge } from "@/components/shared/BacklogOriginBadge";
import type { BacklogIndexEntry } from "@/lib/hooks/useBacklogService";
import { RemoteConnectionIndicator } from "./RemoteConnectionIndicator";
import { isSessionStale } from "@/lib/session-staleness";
import { staleBadge, hostBadge } from "./SessionCard.css";
import {
  row,
  rowPaused,
  rowActive,
  rowSelected,
  statusDot,
  nameCell as nameCellStyle,
  name as nameStyle,
  agentIcon as agentIconStyle,
  path as pathStyle,
  pathLine as pathLineStyle,
  chipsLine as chipsLineStyle,
  elapsed as elapsedStyle,
  elapsedIcon as elapsedIconStyle,
  elapsedSecondLine as elapsedSecondLineStyle,
  actions as actionsStyle,
  primaryActionWrapper,
  inlineActionButton,
  rowOverflowButton,
  memoryBadge,
  memoryBadgeWarning,
  memoryBadgeHigh,
  diffBadge,
  noteIndicator,
  branchCell,
  rowMemoryPressure,
  checkboxCell,
  checkboxButton,
  failureMessageLine,
} from "./SessionRow.css";
import { failureMessageIcon } from "./SessionCard.css";
import type {
  ColumnKey} from "./session-columns";
import {
  DEFAULT_VISIBLE_COLUMNS,
  buildRowGridTemplate,
} from "./session-columns";
import { truncateGoal } from "@/lib/utils/string";

/* eslint-disable no-restricted-syntax -- SessionRowProps is a wide optional-callback bag by design (parent wires per-session actions); splitting is out of scope */
interface SessionRowProps {
  session: Session;
  onClick?: () => void;
  onPause?: () => void;
  onResume?: () => void;
  onDelete?: () => Promise<void> | void;
  onClone?: () => void;
  /** Opens the session on its Info tab, where the "Pull requests" section is (the chip's "+N"). Falls back to `onClick`. */
  onOpenInfo?: () => void;
  onOpenInNewPane?: () => void;
  onNewWorkspace?: () => void;
  onRestart?: (sessionId: string) => Promise<boolean | void>;
  onRetryNow?: (sessionId: string) => Promise<boolean | void>;
  onArchive?: (sessionId: string) => Promise<boolean | void>;
  onUnarchive?: (sessionId: string) => Promise<boolean | void>;
  onCreateCheckpoint?: (sessionId: string, label: string) => Promise<boolean>;
  onSetRateLimitEnabled?: (sessionId: string, enabled: boolean) => void;
  onToggleAutonomousMode?: (sessionId: string, enabled: boolean) => void;
  onTogglePinned?: (sessionId: string, pinned: boolean) => void;
  onToggleAutoApprove?: (sessionId: string, enabled: boolean) => void;
  onSteerAutonomousSession?: (sessionId: string, message: string) => Promise<boolean> | void;
  onClearConversationState?: (sessionId: string) => Promise<boolean>;
  onUpdateTags?: (sessionId: string, tags: string[]) => void;
  onHibernate?: () => void;
  onResumeFromHibernation?: () => void;
  /** When true, hides the Needs Approval SubStatusChip during optimistic clear */
  suppressApprovalSubStatus?: boolean;
  // Minutes of inactivity after which an ACTIVE session is flagged "Stale" (see
  // lib/session-staleness.ts's isSessionStale). Optional/defaulted so existing call
  // sites and tests that don't thread it through keep compiling; SessionList passes
  // the resolved value from useStaleSessionConfig().
  staleThresholdMinutes?: number;
  /** Which optional columns to render. Defaults to DEFAULT_VISIBLE_COLUMNS. */
  visibleColumns?: ColumnKey[];
  /** When true, the checkbox column is interactive and visible on hover/select mode. */
  selectMode?: boolean;
  /** Whether this row is currently in the selected set. */
  isSelected?: boolean;
  /** Called when the checkbox is clicked; receives the native MouseEvent so the parent can inspect e.shiftKey. */
  onToggleSelect?: (e: React.MouseEvent) => void;
  /** Backlog item this session was dispatched from (work/review/triage automation), if any. */
  backlogEntry?: BacklogIndexEntry;
}
/* eslint-enable no-restricted-syntax */

// Module-level constant avoids repeated BigInt(0) allocations in hot render paths.
const BIGINT_ZERO = BigInt(0);

// Name/path are never length-truncated — full text always renders, wrapping
// via `overflowWrap: anywhere` (SessionRow.css.ts) as needed. `Infinity`
// keeps `truncateWorkspacePath`'s home-dir "~" collapsing (not lossy) while
// skipping its length-based truncation entirely.
const ROW_PATH_MAX_LEN = Infinity;

function getStatusDotValue(status: SessionStatus): string {
  switch (status) {
    case SessionStatus.ACTIVE: // includes legacy RUNNING (same wire value = 1)
      return "running";
    case SessionStatus.READY:
      return "idle";
    case SessionStatus.PAUSED:
      return "paused-session";
    case SessionStatus.STOPPED:
      return "paused";
    case SessionStatus.LOADING:
    case SessionStatus.CREATING:
      return "loading";
    case SessionStatus.NEEDS_APPROVAL:
      return "needs-approval";
    case SessionStatus.HIBERNATED:
      return "hibernated";
    case SessionStatus.CRASHED:
      return "crashed";
    case SessionStatus.PERMANENTLY_FAILED:
      return "crashed";
    case SessionStatus.FAILED:
      return "failed";
    default:
      return "idle";
  }
}

const STATUS_DOT_LABELS: Record<string, string> = {
  running: "Running",
  idle: "Idle",
  "paused-session": "Paused",
  paused: "Stopped",
  loading: "Loading",
  "needs-approval": "Needs Approval",
  hibernated: "Hibernated",
  crashed: "Crashed",
  failed: "Failed",
};

function getStatusDotLabel(dotValue: string): string {
  return STATUS_DOT_LABELS[dotValue] ?? dotValue;
}

function formatElapsed(ts?: { seconds: bigint; nanos: number }): string {
  if (!ts || ts.seconds === BIGINT_ZERO) return "";
  const now = Date.now();
  const date = new Date(Number(ts.seconds) * 1000);
  const seconds = Math.floor((now - date.getTime()) / 1000);

  if (seconds < 60) return `${seconds}s`;
  if (seconds < 3600) return `${Math.floor(seconds / 60)}m`;
  if (seconds < 86400) return `${Math.floor(seconds / 3600)}h`;
  return `${Math.floor(seconds / 86400)}d`;
}

function getAgentEmoji(program: string): string {
  const p = program.toLowerCase();
  if (p.includes("claude")) return "✦";
  if (p.includes("aider")) return "⚡";
  if (p.includes("cursor")) return "◎";
  if (p.includes("copilot")) return "◈";
  if (p.includes("gpt") || p.includes("openai")) return "◉";
  if (p.includes("gemini")) return "◆";
  if (p.includes("agy") || p.includes("antigravity")) return "◆";
  return "◇";
}

function getLastActivity(
  session: Session,
): { seconds: bigint; nanos: number } | undefined {
  const moSecs = session.lastMeaningfulOutput?.seconds ?? BIGINT_ZERO;
  const tuSecs = session.lastTerminalUpdate?.seconds ?? BIGINT_ZERO;
  if (moSecs === BIGINT_ZERO && tuSecs === BIGINT_ZERO) return undefined;
  return moSecs >= tuSecs
    ? session.lastMeaningfulOutput
    : session.lastTerminalUpdate;
}

// Builds the row's full-context aria-label (status + optional path/agent/memory/context
// fields) as a single string so it stays screen-reader-accessible regardless of which
// optional columns are visible in the grid — see instance-lock-free-reads-style
// "name assumptions" note: relies on getStatusDotLabel already handling unknown statuses.
function buildSessionRowAriaLabel(
  session: Session,
  dotStatus: string,
  memMB: number,
): string {
  const parts = [`Session ${session.title}, status: ${getStatusDotLabel(dotStatus)}`];
  if (session.existingDir) parts.push(`, path: ${session.existingDir}`);
  if (session.program) parts.push(`, agent: ${session.program}`);
  if (memMB > 0) parts.push(`, memory: ${memMB} MB`);
  if (hasLostContext(session)) parts.push(", context: lost");
  return parts.join("");
}

function SessionRowInner({
  session,
  onClick,
  onPause,
  onResume,
  onDelete,
  onClone,
  onOpenInNewPane,
  onOpenInfo,
  onNewWorkspace,
  onRestart,
  onRetryNow,
  onArchive,
  onUnarchive,
  onCreateCheckpoint,
  onSetRateLimitEnabled,
  onToggleAutonomousMode,
  onTogglePinned,
  onToggleAutoApprove,
  onSteerAutonomousSession,
  onClearConversationState,
  onUpdateTags,
  onHibernate,
  onResumeFromHibernation,
  suppressApprovalSubStatus = false,
  staleThresholdMinutes = 30,
  visibleColumns = DEFAULT_VISIBLE_COLUMNS,
  selectMode = false,
  isSelected = false,
  onToggleSelect,
  backlogEntry,
}: SessionRowProps) {
  const overflowRef = useRef<SessionActionsOverflowHandle>(null);
  const sessionActions = useSessionActions(session.id);

  const dotStatus = getStatusDotValue(session.status);
  const isPaused = session.status === SessionStatus.PAUSED;
  const isNeedsApproval = session.status === SessionStatus.NEEDS_APPROVAL;
  const isHibernated = session.status === SessionStatus.HIBERNATED;
  const isRunning = session.status === SessionStatus.ACTIVE;
  const isCreating = session.status === SessionStatus.CREATING;
  const isFailed = session.status === SessionStatus.FAILED;

  // Cancel/Retry guards (Epic 5.4, async-session-creation) -- shared with
  // SessionCard.tsx via useCreationLifecycleActions.
  const { cancelDisabled, retryDisabled, handleCancelCreation, handleRetryCreation } =
    useCreationLifecycleActions(session.id, isCreating);
  // Sessions needing user attention always show their primary action --
  // Creating/Failed included so Cancel/Retry are clickable immediately
  // without requiring a hover (Epic 5.4/Story 5.4.1's "clickable
  // immediately when creation starts, not gated on any delay").
  const actionsAlwaysVisible =
    isPaused || isNeedsApproval || isHibernated || isCreating || isFailed;
  // session.failureReason is on the wire (types_pb.ts) -- read it directly.
  // Falls back to creation_progress, which the pipeline already sets to a
  // detailed message for GitHubResolutionError/StartupError before the
  // terminal write; Stale doesn't get a fresh setPhase call, so a Stale
  // session without failureReason falls back to the generic message instead
  // of whatever stale progress text it was last showing (same behavior as
  // SessionCard.tsx, which shares this mapping via lib/utils/sessionFailure).
  const failureMessage = isFailed
    ? session.failureReason
      ? getFailureMessage(session.failureReason)
      : session.creationProgress || getFailureMessage("")
    : "";
  const lastActivity = getLastActivity(session);
  const elapsedText = formatElapsed(lastActivity ?? session.updatedAt);
  // Show branch separately if the branch column is visible; otherwise fold into displayName.
  const showBranchCol = visibleColumns.includes("branch");
  const displayName = showBranchCol
    ? session.title
    : session.branch || session.title;

  const trimmedNote = session.note?.trim();
  const noteTooltip = trimmedNote ? truncateGoal(trimmedNote, 120) : undefined;

  const memMB = Number(session.memoryRssMb ?? 0n);
  const memorySeverityClass =
    memMB > 500 ? memoryBadgeHigh : memMB > 300 ? memoryBadgeWarning : "";

  const handleContextMenu = (e: React.MouseEvent<HTMLDivElement>) => {
    e.preventDefault();
    overflowRef.current?.openAt(e.clientX, e.clientY);
  };

  // "+N" stops its click, so it opens the session itself, then points the URL at the PR section.
  const openPullRequests = () => {
    (onOpenInfo ?? onClick)?.();
    openPullRequestsAnchor();
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (
      (e.key === "Enter" || e.key === " ") &&
      !(e.target instanceof HTMLButtonElement) &&
      !(e.target instanceof HTMLInputElement) &&
      !(e.target instanceof HTMLTextAreaElement) &&
      !(e.target instanceof HTMLAnchorElement) &&
      !(e.target instanceof HTMLSelectElement)
    ) {
      e.preventDefault();
      activate(e);
    }
  };

  // In select mode the row picks itself instead of opening; shiftKey extends the range.
  const activate = (e: React.MouseEvent | React.KeyboardEvent) => {
    if (selectMode && onToggleSelect) onToggleSelect(e as React.MouseEvent);
    else onClick?.();
  };

  return (
    <div
      className={[
        row,
        memMB > 500 ? rowMemoryPressure : "",
        isPaused ? rowPaused : "",
        session.status === SessionStatus.ACTIVE &&
        (session.subStatus === SubStatus.PROCESSING ||
          session.subStatus === SubStatus.WAITING_FOR_AGENT)
          ? rowActive
          : "",
        isSelected ? rowSelected : "",
      ]
        .filter(Boolean)
        .join(" ")}
      style={{
        gridTemplateColumns: buildRowGridTemplate(
          visibleColumns ?? DEFAULT_VISIBLE_COLUMNS,
          { reserveCheckbox: true },
        ),
      }}
      data-testid="session-row"
      data-paused={isPaused ? "true" : undefined}
      data-actions-visible={actionsAlwaysVisible ? "true" : undefined}
      onClick={activate}
      onContextMenu={handleContextMenu}
      onKeyDown={handleKeyDown}
      tabIndex={0}
      aria-label={buildSessionRowAriaLabel(session, dotStatus, memMB)}
    >
      {/*
        Checkbox cell — always in DOM to keep the reserved grid column
        occupied. The cell itself (not just the 16px button) toggles
        selection so the full reserved column is clickable; the button's own
        handler stops propagation first, so a click on the button doesn't
        double-toggle via this one.
      */}
      <div
        className={checkboxCell}
        aria-hidden={!selectMode ? "true" : undefined}
        onClick={(e) => {
          e.stopPropagation();
          onToggleSelect?.(e);
        }}
      >
        <button
          role="checkbox"
          aria-checked={isSelected}
          aria-label={`Select session ${displayName || session.id}`}
          tabIndex={selectMode ? 0 : -1}
          data-testid="session-row-checkbox"
          onClick={(e) => {
            e.stopPropagation();
            onToggleSelect?.(e);
          }}
          className={checkboxButton}
        >{/* analytics-exempt */}</button>
      </div>

      {/* Status dot — always visible */}
      <Tooltip label={`Status: ${getStatusDotLabel(dotStatus)}`}>
        <span
          className={statusDot}
          data-status={dotStatus}
          data-testid={`session-status-${dotStatus}`}
          aria-hidden="true"
        />
      </Tooltip>

      {/* Name + path stacked — always visible */}
      <span className={nameCellStyle} data-testid="session-row-name-cell">
        <span className={nameStyle} title={displayName}>
          {displayName}
        </span>
        <span className={pathLineStyle}>
          {session.existingDir && (
            <Tooltip label={session.existingDir} side="bottom">
              <span
                className={pathStyle}
                role="img"
                aria-label={`Path: ${session.existingDir}`}
                data-testid="session-row-path"
              >
                {truncateWorkspacePath(session.existingDir, ROW_PATH_MAX_LEN)}
              </span>
            </Tooltip>
          )}
        </span>
        {/*
          Status/GitHub/backlog chips — their own row, not sharing a flex
          line with the path text. Path length is unbounded (wraps fully, no
          truncation), so mixing chips into that line vertically centered
          short chips against a possibly multi-line-tall path, leaving large
          empty gaps around them.
        */}
        <span className={chipsLineStyle} data-testid="session-row-chips-line">
          {session.status === SessionStatus.ACTIVE &&
            session.subStatus !== SubStatus.UNSPECIFIED &&
            session.subStatus !== SubStatus.READY &&
            !(
              suppressApprovalSubStatus &&
              (session.subStatus === SubStatus.NEEDS_APPROVAL ||
                session.subStatus === SubStatus.INPUT_REQUIRED)
            ) && (
              <SubStatusChip
                subStatus={session.subStatus}
                subagentCount={session.subagentCount}
              />
            )}
          <RevivedContextBadge session={session} />
          {isSessionStale(session, staleThresholdMinutes) && (
            <span
              role="img"
              aria-label={`Stale — no output for over ${staleThresholdMinutes} minutes`}
              className={staleBadge}
            >
              🟠 Stale
            </span>
          )}
          {/* Row-mode counterpart of SessionCard.tsx's host badge (registry entry:
              docs/registry/features/frontend/remote-host-badge.json, lists both files --
              this file's own // +feature: remote-host-badge marker above is a second, duplicate
              marker the frontend scanner will warn-and-skip in favor of whichever file it walks
              first; the per-feature JSON file is hand-maintained and is the actual source of
              truth for which paths are listed, not the scanner's pick -- the JSON's `alsoIn`
              field documenting both files is a new convention this feature introduced, not a
              pre-existing repo pattern; see that file's note for the reasoning). SessionList.tsx's default
              displayMode is "row" (SessionRow, this file), and "card" mode (SessionCard.tsx) is
              reached only via the list header's view toggle, so the badge needs to exist in
              both or most users never see it at all. Added while writing
              remote-workspaces.spec.ts (ssh-remote-workspaces Phase 6 Epic 6.3), which found
              the row-mode gap by actually exercising the default view in a browser. */}
          {session.remoteName && (
            <span
              className={hostBadge}
              role="img"
              title={`Running on ${session.remoteName}`}
              aria-label={`Running on ${session.remoteName}`}
              data-testid="host-badge"
            >
              <span aria-hidden="true">🖥️</span> {session.remoteName}
            </span>
          )}
          {session.remoteName && (
            <RemoteConnectionIndicator remoteName={session.remoteName} />
          )}
          <SessionPullRequestBadge session={session} onOpenPullRequests={openPullRequests} />
          <BacklogOriginBadge entry={backlogEntry} compact={true} />
          {noteTooltip && (
            <Tooltip label={noteTooltip}>
              <span
                className={noteIndicator}
                role="img"
                aria-label="Has a note"
                data-testid="badge-has-note"
              >
                📝
              </span>
            </Tooltip>
          )}
        </span>
        {/*
          Persistent Failed-state message — row-layout equivalent of
          SessionCard.tsx's failure-message row (design/ux.md Surface 3: the
          toast in Epic 5.3 is transient, this line is not). Third line in
          nameCell, under the name and path lines. Retry-button extension
          point (Epic 5.4) is left for that epic, not built here -- same
          scope boundary as SessionCard.tsx's equivalent block.
        */}
        {isFailed && (
          <span className={failureMessageLine}>
            <span className={failureMessageIcon} aria-hidden="true">⚠</span>
            <span data-testid="failure-message">{failureMessage}</span>
          </span>
        )}
        {visibleColumns.includes("elapsed") && (
          <span className={elapsedSecondLineStyle}>
            <time
              className={elapsedStyle}
              dateTime={
                lastActivity
                  ? new Date(Number(lastActivity.seconds) * 1000).toISOString()
                  : undefined
              }
              title={
                lastActivity
                  ? new Date(Number(lastActivity.seconds) * 1000).toLocaleString()
                  : undefined
              }
              aria-label={
                elapsedText ? `Last active: ${elapsedText}` : "No recent activity"
              }
            >
              {elapsedText ? (
                <>
                  <span className={elapsedIconStyle} aria-hidden="true">
                    ⏱
                  </span>
                  {elapsedText}
                </>
              ) : (
                <span style={{ opacity: 0.3 }}>—</span>
              )}
            </time>
          </span>
        )}
      </span>

      {/* Agent icon — optional column, only when there's a program to show */}
      {visibleColumns.includes("agent") && session.program && (
        <Tooltip label={session.program}>
          <span
            className={agentIconStyle}
            role="img"
            tabIndex={0}
            aria-label={`Agent: ${session.program}`}
          >
            {getAgentEmoji(session.program)}
          </span>
        </Tooltip>
      )}

      {/* Diff stats — optional column */}
      {visibleColumns.includes("diff") && (
        <span
          className={diffBadge}
          role={
            session.diffStats &&
            (session.diffStats.added > 0 || session.diffStats.removed > 0)
              ? "img"
              : undefined
          }
          aria-label={
            session.diffStats &&
            (session.diffStats.added > 0 || session.diffStats.removed > 0)
              ? `Diff: +${session.diffStats.added} -${session.diffStats.removed}`
              : undefined
          }
          aria-hidden={
            session.diffStats &&
            (session.diffStats.added > 0 || session.diffStats.removed > 0)
              ? undefined
              : "true"
          }
        >
          {session.diffStats &&
          (session.diffStats.added > 0 || session.diffStats.removed > 0) ? (
            <>
              <span style={{ color: "var(--success)" }}>
                +{session.diffStats.added}
              </span>{" "}
              <span style={{ color: "var(--error)" }}>
                -{session.diffStats.removed}
              </span>
            </>
          ) : (
            <span style={{ opacity: 0.3 }}>—</span>
          )}
        </span>
      )}

      {/* Memory usage — optional column, colored by severity, only when there's real RSS data */}
      {visibleColumns.includes("memory") && memMB > 0 && (
        <Tooltip label={`Process RSS: ${memMB} MB`}>
          <span
            className={[memoryBadge, memorySeverityClass]
              .filter(Boolean)
              .join(" ")}
            role="img"
            tabIndex={0}
            aria-label={`${memMB} MB RAM`}
          >
            {memMB >= 1024 ? `${(memMB / 1024).toFixed(1)} GB` : `${memMB} MB`}
          </span>
        </Tooltip>
      )}

      {/* Branch — optional column */}
      {visibleColumns.includes("branch") && (
        <span
          className={branchCell}
          role="img"
          title={session.branch || undefined}
          aria-label={
            session.branch ? `Branch: ${session.branch}` : "No branch"
          }
        >
          {session.branch || <span style={{ opacity: 0.3 }}>—</span>}
        </span>
      )}

      {/* Actions: primary (hover-only unless needs attention) + overflow (always visible) */}
      <span className={actionsStyle} role="group" aria-label="Session actions">
        <span className={primaryActionWrapper} role="presentation">
          {(isPaused || isNeedsApproval) && onResume && (
            <button
              className={inlineActionButton}
              onClick={(e) => {
                e.stopPropagation();
                onResume();
              }}
              aria-label={`Resume session ${session.title}`}
            >{/* analytics-exempt */}
              <span aria-hidden="true">▶️</span> Resume
            </button>
          )}
          {isHibernated && onResumeFromHibernation && (
            <button
              className={inlineActionButton}
              onClick={(e) => {
                e.stopPropagation();
                onResumeFromHibernation();
              }}
              aria-label={`Wake session ${session.title} from hibernation`}
            >{/* analytics-exempt */}
              <span aria-hidden="true">▶️</span> Resume
            </button>
          )}
          {isRunning && !isCreating && onPause && (
            <button
              className={inlineActionButton}
              onClick={(e) => {
                e.stopPropagation();
                onPause();
              }}
              aria-label={`Pause session ${session.title}`}
            >{/* analytics-exempt */}
              <span aria-hidden="true">⏸️</span> Pause
            </button>
          )}
          {/*
            Cancel button (Epic 5.4/Story 5.4.1) — clickable immediately,
            not gated on any delay. On success the instance is deleted
            server-side and the row is removed from the list; on a
            lost-race FailedPrecondition the normal stream status update
            takes over instead of a Cancelled flash.
          */}
          {isCreating && (
            <button
              className={inlineActionButton}
              onClick={handleCancelCreation}
              disabled={cancelDisabled}
              aria-label="Cancel session creation"
              data-testid="cancel-creation-button"
            >{/* analytics-exempt */}
              Cancel
            </button>
          )}
          {/*
            Retry button (Epic 5.4/Story 5.4.2) — transitions the SAME row
            in place (Failed -> Creating), never a second row. Disabled
            synchronously on click so a double-click only fires one RPC.
          */}
          {isFailed && (
            <button
              className={inlineActionButton}
              onClick={handleRetryCreation}
              disabled={retryDisabled}
              aria-label="Retry creating session"
              data-testid="retry-creation-button"
            >{/* analytics-exempt */}
              Retry
            </button>
          )}
        </span>
        <SessionActionsOverflow
          ref={overflowRef}
          session={session}
          showPrimaryAction={false}
          buttonClassName={rowOverflowButton}
          onPause={onPause}
          onResume={onResume}
          onHibernate={onHibernate}
          onResumeFromHibernation={onResumeFromHibernation}
          onDelete={onDelete}
          onClone={onClone}
          onOpenInNewPane={onOpenInNewPane}
          onNewWorkspace={onNewWorkspace}
          onRestart={onRestart}
          onRetryNow={onRetryNow}
          onArchive={onArchive}
          onUnarchive={onUnarchive}
          onCreateCheckpoint={onCreateCheckpoint}
          onSetRateLimitEnabled={onSetRateLimitEnabled}
          onToggleAutonomousMode={onToggleAutonomousMode}
          onTogglePinned={onTogglePinned}
          onToggleAutoApprove={onToggleAutoApprove}
          onSteerAutonomousSession={onSteerAutonomousSession}
          onClearConversationState={onClearConversationState}
          onUpdateTags={onUpdateTags}
          onChangeProgram={async (_id, program) => {
            const result = await sessionActions.update({ program });
            if (!result) throw new Error("Failed to change program.");
          }}
        />
      </span>
      {/*
        Persistent live region for creation progress AND Failed-state
        announcements -- mirrors SessionCard.tsx's single reused role="status"
        span (plan.md Story 5.2.2 / design/ux.md's "one live region, not
        two"). aria-live flips polite (routine Creating progress) ->
        assertive (a Failed transition is worth interrupting for) via
        attribute mutation on this node, not a remount. Always in the DOM
        (not conditionally mounted), visually hidden via the same
        sr-only-style pattern as SessionCard.tsx's version (this file has no
        shared sr-only class today). Absolutely positioned, so it does not
        consume a grid track in this row's CSS grid layout.
      */}
      <span
        role="status"
        aria-live={isFailed ? "assertive" : "polite"}
        id={`creation-status-${session.id}`}
        data-testid="creation-live-region"
        style={{ position: "absolute", width: 1, height: 1, overflow: "hidden", clipPath: "inset(50%)", whiteSpace: "nowrap" }}
      >
        {isFailed ? failureMessage : isCreating ? (session.creationProgress || "Starting session...") : ""}
      </span>
    </div>
  );
}

export const SessionRow = memo(SessionRowInner);
