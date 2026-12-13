import type { LinkedSession } from "@/lib/hooks/useBacklogService";

/**
 * Story 3.2.2's Jules gating result. `reason` is non-null exactly when
 * `disabled` is true and mirrors the precedence order below. `hidden` means
 * the feature itself is off (`GetJulesConfig.enabled === false`) — the
 * button renders nothing at all rather than a disabled affordance.
 */
export interface JulesDispatchGate {
  hidden: boolean;
  disabled: boolean;
  reason: string | null;
  /** The branch JulesDispatchDialog should open pre-filled with. */
  branch: string;
  /** Set when no session has a branch, so dispatching creates `branch`. */
  needsBranchCreation?: boolean;
  /** Why the server would refuse this item; the dialog shows it and blocks
   * submit before the user consents to anything. */
  blockedReason?: string;
}

/** The item fields resolveJulesDispatchGate reads. */
export interface JulesGateItem {
  id: string;
  status: string;
  planApproved: boolean;
  skipPlanning: boolean;
  itemType?: string;
}

/** Mirrors BacklogService.CheckStartable's epic, session, status and plan checks. */
function blockedReasonFor(item: JulesGateItem, sessions: LinkedSession[]): string | undefined {
  if (item.itemType === "epic") return "This item is an epic. Dispatch one of its children instead.";
  if (item.status === "in_progress" && sessions.some((s) => s.role === "work" && !s.endedAt)) {
    return "A local work session is still running on this item. Stop it before dispatching to Jules.";
  }
  if (item.status === "in_progress") return undefined;
  if (item.status !== "ready") {
    return `Jules can only take an item that is Ready or In Progress; this one is ${item.status}.`;
  }
  if (item.planApproved || item.skipPlanning) return undefined;
  return "Approve this item's plan, or set it to skip planning, before dispatching to Jules.";
}

/** Must match jules.SuggestBranchName (jules/branch_slug.go). */
export function suggestBranchName(itemId: string): string {
  return `jules/${itemId.replace(/^bl_/, "").slice(0, 12)}`;
}

/** The subset of GetJulesConfig's response resolveJulesDispatchGate needs. */
export interface JulesConfigForGate {
  enabled: boolean;
  hasApiKey: boolean;
}

/**
 * Single source of truth for Story 3.2.2's "Dispatch to Jules" gating,
 * resolved entirely over GetJulesConfig + the item's already-loaded
 * sessions — no new RPC field. Called once from BacklogItemDetail.tsx and
 * passed down to the presentational ActionsSection, which does no gating
 * computation of its own (mirrors derivePlanReviewStatus's role for the
 * plan-review gate).
 *
 * Precedence order from ux.md §3.1 — only the first matching condition
 * applies, so e.g. "no key" and "session already open" both being true always
 * reads as "no key" alone, never both at once: feature off (hidden) -> no key ->
 * Jules session already open -> enabled. `branch` is the
 * newest non-empty worktreeBranch across the item's sessions, the same
 * value SessionsSection's per-row branch badge reads (§4.1) — sessions is
 * in creation order, so `.at(-1)` on the filtered list is the newest. With no
 * such branch, `branch` is a suggested new one.
 */
export function resolveJulesDispatchGate(
  julesConfig: JulesConfigForGate | null,
  sessions: LinkedSession[],
  item: JulesGateItem | null | undefined,
): JulesDispatchGate | undefined {
  if (!julesConfig || !julesConfig.enabled) return { hidden: true, disabled: true, reason: null, branch: "" };

  const branch = sessions.filter((s) => !!s.worktreeBranch).at(-1)?.worktreeBranch ?? "";

  if (!julesConfig.hasApiKey) {
    return {
      hidden: false,
      disabled: true,
      reason: "Add a Jules API key in Settings to enable cloud sessions.",
      branch,
    };
  }

  const hasOpenJulesSession = sessions.some((s) => s.role === "jules_work" && !s.endedAt);
  if (hasOpenJulesSession) {
    return {
      hidden: false,
      disabled: true,
      reason: "A Jules session is already running for this item.",
      branch,
    };
  }

  const gate: JulesDispatchGate = { hidden: false, disabled: false, reason: null, branch };
  const blockedReason = item ? blockedReasonFor(item, sessions) : undefined;
  if (blockedReason) gate.blockedReason = blockedReason;
  if (!branch) {
    gate.branch = suggestBranchName(item?.id ?? "");
    gate.needsBranchCreation = true;
  }
  return gate;
}
