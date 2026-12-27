# Build vs. Buy Research: Diagnose & Nudge Status-Change Proposals

## 1. Action Confirmation UI — Build with ModalFrame (BUY the primitive)

**Question**: Does the codebase already use Radix UI Dialog? Is there a React hook for
confirmation that could simplify the Apply confirm modal? Or is `ModalFrame` already
the right primitive?

**Findings**:

`ModalFrame` (`web-app/src/components/ui/ModalFrame.tsx`) is backed by
`@radix-ui/react-dialog` (^1.1.15 — already in `package.json`). It wraps Radix's
focus trap, focus restore, Escape, backdrop dismissal, body scroll lock, portal and
`aria-modal`, adding placement variants (dialog / sheet / drawer), size presets and
reduced-motion animation. It already has an `role="alertdialog"` prop for
confirmations of consequential actions.

There is **no** third-party confirmation hook (`use-confirmation`, `react-confirm`, or
Tanstack mutation pattern). But there are two ready-made in-tree confirmation patterns
to follow:

- `DeleteSessionConfirmModal.tsx` — inline `ModalFrame role="alertdialog"` with a
  cancel-first focus strategy (`focus={{ initial: cancelRef }}`).
- `BacklogBulkActions.tsx` — inline `ModalFrame role="alertdialog"` with a local
  `useState<boolean>` guard. Same structure.
- `PullRequestDialogs.tsx` — exports a reusable `ConfirmPrDialog` built on `ModalFrame`
  plus a local `busy/failed` state machine.

**Verdict**: **BUY** `ModalFrame` as the primitive. Build a lightweight confirm modal
(`StatusChangeConfirmModal`) inside `WorkflowSuggestionsSection` following the
`DeleteSessionConfirmModal` / `BacklogBulkActions` pattern — `useState` to track the
pending suggestion, `ModalFrame role="alertdialog"` with cancel-first focus. No new
library needed.

---

## 2. Protobuf Enum vs. String for `target_status` — Match existing string pattern

**Question**: Are other status fields in the proto using string or enum? What is the
existing pattern and what are the tradeoffs?

**Findings**:

`TransitionBacklogItemStatusRequest` (backlog.proto line 957) already uses a bare
`string target_status = 2;` for its status argument. The `WorkflowSuggestion` message
(line 183) similarly uses `string action_type = 2;`. The domain layer validates against
the `BacklogStatus` Go type at the service boundary (`domain.CanTransitionBacklog`).

The only `enum` usages for related concepts are `WorkflowEngineMode`,
`WorkflowEngineReviewState`, and `StuckReason` — all for new-ish concepts where the
proto enum was introduced as the first representation. For `BacklogStatus`, the wire
representation is intentionally a plain string because:

1. The status values are user-configurable (custom workflow stages via
   `ConfiguredWorkflowEngine`), so a closed proto enum would be a lie.
2. The existing `TransitionBacklogItemStatusRequest.target_status` is already a string;
   `WorkflowSuggestion.target_status` must be the same type to be passable to the same
   RPC without a conversion.

**Verdict**: Use `optional string target_status = 7;` in `WorkflowSuggestion` (next
available field number after `dismissed = 6`). Match `TransitionBacklogItemStatusRequest`'s
existing pattern. Do **not** introduce a proto enum for `BacklogStatus` — the custom
workflow-stages feature already broke that assumption.

---

## 3. State Machine Enforcement — Reuse `domain.CanTransitionBacklog`

**Question**: Is there an existing transition validator that could be reused to validate
`target_status` values in the MCP tool handler?

**Findings**:

Yes. `session/domain/backlog.go` exports two functions:

- `CanTransitionBacklog(from, to BacklogStatus) bool` — checks the static
  `validTransitions` map (the built-in state machine).
- `ValidTransitions() map[BacklogStatus]map[BacklogStatus]bool` — returns a snapshot
  for callers that need a local copy.

The `WorkflowEngineIface` (at `session/domain/workflow_engine_iface.go`) exposes a
richer `CanTransition(from, to BacklogStatus, fallback *StageConfigSnapshot) bool` that
accounts for custom workflow stages. The custom-stage engine is wired at the composition
root (`server/dependencies.go`).

The `suggestWorkflowAction` handler in `server/mcp/tools_diagnose_actions.go` already
has access to `dh.storage` (which wraps the `EntRepository`). The handler should:

1. If `target_status` is provided, call `domain.BacklogStatusFromString(target_status)`
   to validate it is a known status slug.
2. Optionally fetch the item's current status and call `CanTransitionBacklog` to surface
   a clear error when the proposed transition is structurally forbidden — this gives the
   diagnose agent immediate feedback rather than deferring to the user's apply click.

The `suggest_workflow_action` tool does **not** execute the transition; it only records
the proposal. So the full `WorkflowEngine.CanTransition` call (which queries custom
stage config from the DB) is optional in the MCP tool. The mandatory enforcement lives
in `RawTransitionBacklogItemStatusWithNote`, which runs `CanTransitionBacklog` and the
engine's gate checks before writing.

**Verdict**: **BUY** `domain.CanTransitionBacklog` for fast structural validation in the
MCP tool. The service-layer enforcement already exists; nothing new needs to be built for
the enforcement path.

---

## 4. Notification / Badge for Pending Suggestions — Extend existing review queue; no new subscription

**Question**: Does the existing notification system (review queue badge,
`useReviewQueueContext`) already surface per-item metadata that could be extended?
Or would a new subscription field be needed?

**Findings**:

The review-queue badge (`ReviewQueueNavBadge`) reads from `useReviewQueueContext`, which
wraps a `WatchReviewQueue` streaming RPC. The queue items are `ReviewItem` proto messages
(types.proto line 956) that contain a `metadata map<string, string>` field (field 8).

`WorkflowSuggestions` are **not** currently part of `ReviewItem` or the
`WatchReviewQueue` stream. They are a field of `BacklogItem` (backlog.proto line 368:
`repeated WorkflowSuggestion workflow_suggestions = 49`), not of the session-centric
`ReviewItem`.

The `needsDecision` counting rule (queueCounting.ts) gates purely on `item.priority`
(`Priority.LOW` = informational). The badge count therefore cannot reflect pending
workflow suggestions without either:

a) **Extending `ReviewItem`** to carry a `has_pending_suggestions bool` or
   `pending_suggestion_count int32`, populated server-side from the linked backlog
   item's active suggestions — requires proto and service changes.

b) **Re-purposing the backlog-item watch** already subscribed in `BacklogItemDetail` and
   the review-queue page's item detail pane — `workflowSuggestions` is already in the
   `BacklogItem` wire type (`useBacklogService.ts` line 265). The panel already renders
   `WorkflowSuggestionsSection` when active suggestions exist. No extra subscription is
   needed to show the Apply button within the item detail pane.

For the **initial scope** (apply from the backlog item detail pane and from the item
detail inside the review-queue page), option (b) is sufficient and already wired — the
suggestion data arrives on every `BacklogItem` update. For a **nav-badge count of pending
suggestions**, option (a) is the right path, but it is a separate, deferred concern.

**Verdict**: **No new subscription needed** for the Apply button itself — the data is
already in the `BacklogItem` stream. Surfacing a nav-badge count requires a small proto
extension to `ReviewItem` and a server-side population step, deferred to a follow-up.

---

## Summary

| Sub-problem | Verdict | Key reuse |
|---|---|---|
| Confirm modal UI | BUY `ModalFrame` (Radix Dialog) | `DeleteSessionConfirmModal`/`BacklogBulkActions` pattern |
| Proto type for `target_status` | Build `optional string` field | Match `TransitionBacklogItemStatusRequest` |
| Transition validation | BUY `domain.CanTransitionBacklog` | Already enforced at the write layer |
| Notification / badge | BUY existing `BacklogItem` stream for the apply button; defer badge count | No new subscription for initial scope |
