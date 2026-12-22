# Feature Research: Diagnose Agent Proposing Status Changes

## 1. Existing "Agent Proposes, Operator Approves" Patterns

### GateVerdictBox — Inline ModalFrame Confirm
`web-app/src/components/backlog/GateVerdictBox.tsx` is the closest precedent. When the user clicks "Skip gate", it renders a `<ModalFrame role="alertdialog" size="sm">` **inline inside the component** (not hoisted to a page-level state slot). It passes `focus={{ restore: skipLinkRef }}` so focus returns to the trigger. The confirm button calls `props.onSkipGate()` directly; there is no separate mutation hook threaded through the page. This inline-modal pattern keeps the component self-contained and is the right model for the "Apply" confirm on a suggestion card.

### GuidanceRequestPanel — Persistent Durable Requests
`web-app/src/components/guidance/GuidanceRequestPanel.tsx` handles durable guidance requests (agent asks operator a question; operator types an answer). It lives as `<GuidanceRequestPanel scope="backlog-item" scopeKey={item.id} />` at the bottom of `BacklogItemDetail.tsx` (line 1679). The pattern: the agent writes a durable record, the UI renders it persistently, and the operator acts on it inline. `WorkflowSuggestionsSection` follows the same design — the agent posts a suggestion, the operator sees it in the item detail — but currently only offers Dismiss, not Apply.

### ApproveVerdict / OverrideVerdict / SkipGate — Page-Level Handler Delegation
In `BacklogItemDetail.tsx`, the handler (`handleAction`) handles `approve_plan`, `override_verdict`, `skip_gate`, etc. via callbacks passed down from the page. `transitionStatus` and `archiveBacklogItem` are obtained from `useBacklogService()` and passed into `handleAction`. For the new Apply path, the same approach works: `WorkflowSuggestionsSection` gains an `onApply` prop called with `(itemId, suggestion)`, the parent (BacklogItemDetail or the review-queue page) supplies the handler.

### DeleteSessionConfirmModal — ModalFrame Alertdialog Template
`web-app/src/app/DeleteSessionConfirmModal.tsx` is a clean, reusable template for destructive confirmations using `ModalFrame`. Props: `onCancel`, `onConfirm: (id) => Promise<void>`, `returnFocusRef`. The status-transition confirm dialog can follow this shape: `role="alertdialog"`, Cancel + "Apply" (non-destructive phrasing) or Cancel + "Archive" (for the archive case).

## 2. TransitionBacklogItemStatus CAS Guard

`TransitionBacklogItemStatusRequest` (proto line 957) has four fields:
- `item_id` — required
- `target_status` — the desired next status
- `expected_status` — CAS: the status the UI observed when it last fetched the item
- `expected_updated_at` — CAS: the `updated_at` timestamp at that same read

The server's `RawTransitionBacklogItemStatusWithNote` (session/backlogstore/status_writers.go line 280) issues a conditional `UPDATE WHERE status=expected_status AND updated_at=expected_updated_at`. If 0 rows are affected, it re-fetches and returns `domain.ErrPreconditionFailed` with the actual status. The Go RPC handler maps `ErrPreconditionFailed` to a Connect error (FAILED_PRECONDITION), which the client must surface to the operator as a stale-state retry prompt.

For the UI: when the operator clicks Apply on a suggestion card, the handler must pass `expectedStatus: item.status` and `expectedUpdatedAt: item.updatedAt` from the **currently displayed item** (not the suggestion's creation-time snapshot). Both values are present in the `BacklogItem` type from `useBacklogService.ts` (fields `status` and `updatedAt`).

The client-side hook `transitionStatus` in `useBacklogService.ts` (line 1269) already accepts `expectedStatus` and `expectedUpdatedAt` as optional fields in its `options` parameter.

**The `allowed_transitions` proto field** (BacklogItem field 32, line 304–308) lists the statuses the server's WorkflowEngine allows from the item's current status. The UI must read this field and only offer Apply for suggestions whose `target_status` is present in `allowedTransitions`. If the target is not present, the card should disable Apply and explain why (e.g., "not permitted from current status").

## 3. Archive vs. TransitionBacklogItemStatus — State Machine

`ArchiveBacklogItem` (`ArchiveBacklogItemRequest`, proto line 851) is a **separate RPC** from `TransitionBacklogItemStatus`. It is not gated by the workflow engine's `CanTransition` check and does not require `expected_status` / `expected_updated_at`. It sets `archived_at` and transitions status to `archived` directly. It applies to items in **any** non-archived status.

`TransitionBacklogItemStatus` enforces the workflow engine's transition graph. The status values are (domain/backlog.go line 74–83):
```
idea → refining → ready → queued → in_progress → review → pr_pending → done
```
The `archived` status is a terminal; `ArchiveBacklogItem` is the only production path to it (there is no transition to `archived` via `TransitionBacklogItemStatus`'s normal path — `archived` is not a standard workflow target). There is also a `done` status as the normal terminal.

**Design consequence**: The agent's `suggest_workflow_action` with `action_type: transition_status` should map to two different RPCs depending on the `target_status`:
- `target_status == "archived"` → call `ArchiveBacklogItem`. No CAS fields needed. No `allowedTransitions` check needed (always allowed).
- Any other target status → call `TransitionBacklogItemStatus` with `expected_status` + `expected_updated_at` from the live item. Must check `allowedTransitions`.

The new `target_status` field on `WorkflowSuggestionData` and the proto `WorkflowSuggestion` message needs to carry the intended target so the UI knows which path to take. The agent sets it at suggestion-creation time; the UI reads it at apply-time.

## 4. Concurrent Suggestion Apply Race

Two concurrent `Apply` clicks on suggestions targeting the same item (or one click and an autonomous transition racing the UI) will hit the same CAS guard:
- Both read the same `expected_status`/`expected_updated_at`.
- The first write succeeds; the second gets `ErrPreconditionFailed` (0 rows updated).
- The UI must catch this error and show the operator a message: "Status has already changed — the item is now `<new status>`. Review and try again."

For the archive path (`ArchiveBacklogItem`), the server must be idempotent — archiving an already-archived item should return success (or at minimum a non-error status), since there is no CAS.

**Suggestion stale-state display**: After an Apply succeeds, the surviving suggestion cards should recheck their `target_status` against the item's new `allowedTransitions`. Cards for transitions that are now illegal (because the item moved) should disable their Apply button, not silently error when the user clicks them later.

## 5. Operator Needs Beyond the ACs

**Review-queue page gap**: `WorkflowSuggestionsSection` is embedded in `BacklogItemDetail.tsx` (line 1837), which is used in the main `/backlog` page's drawer. The `/review-queue` page uses `SessionDetail` / `ReviewQueuePanel` and **does not currently render `BacklogItemDetail`**. It calls `useBacklogSessionIndex()` for a badge but has no path to `WorkflowSuggestionsSection`. Adding it requires either:
  1. Surfacing `WorkflowSuggestions` in the session-detail context sidebar that the review-queue renders for each session (likely through the linked backlog item), or
  2. Rendering `WorkflowSuggestionsSection` in the `BacklogItemPanel` component (`web-app/src/components/backlog/BacklogItemPanel.tsx`) that is already embedded inside session views as the linked-item panel. This is the lower-cost path: `BacklogItemPanel` already fetches the full `BacklogItem` and re-renders live from the Redux store; adding `WorkflowSuggestionsSection` and wiring `onDismiss`/`onApply` there reaches the review queue without touching the queue page itself.

**Diagnostic evidence visibility**: When an operator is asked to approve a status change, they need to understand the rationale. The suggestion's `recommendation` text is the primary evidence. However, the diagnose session that produced the suggestion also has a `diagnoseResult.summary` and a link to the full transcript (`DiagnoseSessionPanel`). The design should make it easy to view the transcript before approving. The `DiagnoseSessionPanel` link "View transcript →" is already present in `BacklogItemDetail`'s Sessions section; the confirmation modal should include a link to the originating session's transcript.

**Analytics gap**: The existing dismiss analytics event is `backlog_dismiss_workflow_suggestion`. An apply event `backlog_apply_workflow_suggestion` should track `action_type`, whether the apply succeeded, and whether it triggered a CAS retry.

**After-Apply cleanup**: Applying a suggestion does not automatically dismiss it. If the status transition succeeds, the suggestion card should be dismissed (or at minimum visually updated) so the operator does not re-apply. The simplest design: on successful apply, call `dismissWorkflowSuggestion` for that card, then refresh the item. This is a single sequential async call, not a new RPC.
