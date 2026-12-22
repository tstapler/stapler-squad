# Requirements: Diagnose & Nudge — Propose Status Changes

## Context

The existing diagnose agent can already call `suggest_workflow_action` with
`action_type=transition_status` and a free-text `recommendation`. However the
suggestion only surfaces as a dismissible text card on `BacklogItemDetail`; the
user has no path to _apply_ it, and the card doesn't appear in the review-queue
page at all. This feature closes that loop by:

1. Making `transition_status` suggestions carry a machine-readable `target_status`
   field so the UI can execute the transition.
2. Adding an **Apply** button to suggestion cards that shows a ModalFrame confirm
   dialog before calling the existing `TransitionBacklogItemStatus` or
   `ArchiveBacklogItem` RPCs.
3. Surfacing actionable suggestions in `BacklogItemPanel` (embedded in
   SessionDetail on the review-queue page) so the operator can act without
   leaving the queue.
4. Optionally notifying the user when a new actionable suggestion arrives.

## Item Details

**Title**: In stapler-squad can we make sure that the diagnose and nudge agent
can propose status changes etc for the user to approve/deny like moving
something to done or archived/abandoned. We should make sure this integration is
comprehensive so that we can use the same sort of choice modals, and do it from
our review queue page (the new version) in a cohesive method

**Category**: feature

## Acceptance Criteria

### AC-1 — `suggest_workflow_action` accepts `target_status`
When a diagnose session calls `suggest_workflow_action` with
`action_type=transition_status`, the tool **must** accept an optional
`target_status` parameter (enum: `ready | queued | in_progress | review | done |
archived`). The stored `WorkflowSuggestionData` includes `target_status`
(empty string when not provided).

### AC-2 — Apply button on `transition_status` suggestion cards (BacklogItemDetail)
In `WorkflowSuggestionsSection`, a suggestion with `action_type=transition_status`
and a non-empty `target_status` shows an **Apply** button alongside the existing
**Dismiss** button. All other suggestion cards continue to show Dismiss only.

### AC-3 — Apply confirmation modal
Clicking **Apply** on a `transition_status` suggestion opens a `ModalFrame`
(`role=alertdialog`) that shows the item title, the recommended `target_status`,
and the agent's `recommendation` text. It has **Confirm** and **Cancel** buttons.
Confirming calls `TransitionBacklogItemStatus` (or `ArchiveBacklogItem` when
`target_status=archived`) and dismisses the suggestion on success. Cancelling
closes the modal without side effects.

### AC-4 — Apply dismisses suggestion on success
On a successful status transition triggered from a suggestion Apply, the
suggestion is automatically dismissed (server-side `DismissWorkflowSuggestion`)
so the card disappears without a separate Dismiss click.

### AC-5 — Error handling on Apply
If the transition RPC returns an error (e.g. CAS guard fails, invalid
transition), the modal stays open and shows an error message. The suggestion is
NOT dismissed. The user can retry or cancel.

### AC-6 — `WorkflowSuggestionsSection` in `BacklogItemPanel` (review queue)
`BacklogItemPanel` (shown in SessionDetail on the review-queue page) renders an
`WorkflowSuggestionsSection` for the linked backlog item when the item has at
least one active (non-dismissed) suggestion. The section supports the same Apply
/ Dismiss flow as AC-2 through AC-5.

### AC-7 — Review queue entry badge / indicator
When a backlog item linked to a session in the review queue has ≥1 active
`transition_status` suggestion with a `target_status`, the session's queue entry
shows a visual indicator (badge or icon) so the operator knows a decision is
waiting before opening the detail.

### AC-8 — Feature flag
The Apply-button behaviour (AC-2 through AC-5) and the BacklogItemPanel section
(AC-6) are gated behind the existing `diagnose-session-panel` feature flag
(default off). The badge in AC-7 may use the same flag or a sub-flag.

### AC-9 — MCP tool schema golden test passes
After adding `target_status` to `suggest_workflow_action`, `make lint` (which
includes `server/mcp/tool_schema_golden_test.go`) passes with the updated hash.

### AC-10 — Tests
- Unit tests for the Apply confirm modal component (renders, confirms, cancels,
  error state).
- Unit test that `WorkflowSuggestionsSection` renders Apply only for
  `transition_status` with non-empty `target_status`.
- Unit test for `BacklogItemPanel` rendering the suggestions section.
- Go unit test that `suggest_workflow_action` persists `target_status` and that
  an empty/unrecognised value is rejected.

## Out of Scope

- Proposing changes to item description, priority, or labels (only status
  transitions in this iteration).
- Auto-applying suggestions without user confirmation.
- Surfacing suggestions on the notifications page or as toast notifications.
- MCP tool for `set_config` or `operator_note` apply flows.
