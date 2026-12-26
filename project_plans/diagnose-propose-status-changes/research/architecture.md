# Architecture Research: Diagnose & Nudge — Propose Status Changes

## Q1: WorkflowSuggestion Storage Layer

**Location:** `session/backlogstore/diagnose.go` + `session/domain/backlogdto/backlog_workflow_suggestion_data.go`

**Mechanism:** `BacklogItem.workflow_suggestions` is a JSON text column (ent schema `session/ent/schema/backlog_item.go:132`). Mutations go through `Backlog.mutateWorkflowSuggestions`, which opens a serializable transaction, reads the column, decodes it via `ParseWorkflowSuggestions`, runs a user-supplied mutator function, re-encodes, and saves. After commit it publishes `ChangeItemUpdated{UpdatedFields: ["workflowSuggestions"]}` so the streaming watch propagates immediately to all connected clients.

**DTO today** (`backlog_workflow_suggestion_data.go`):
```go
type WorkflowSuggestionData struct {
    SuggestionID   string    `json:"suggestion_id"`
    ActionType     string    `json:"action_type"`    // "transition_status" | "set_config" | "operator_note"
    Recommendation string    `json:"recommendation"`
    SessionUUID    string    `json:"session_uuid"`
    CreatedAt      time.Time `json:"created_at"`
    Dismissed      bool      `json:"dismissed"`
}
```

**Gap:** There is no `TargetStatus` field anywhere — not in the DTO, not in the proto `WorkflowSuggestion` message (proto field numbers 1-6 used), not in the MCP tool params. Adding it requires:
1. `WorkflowSuggestionData.TargetStatus string` (new JSON key `target_status`; additive — existing rows decode fine with zero value)
2. `WorkflowSuggestion` proto: new `string target_status = 7;`
3. MCP tool `suggest_workflow_action`: new optional string param `target_status` (required when `action_type == "transition_status"`)
4. `AppendWorkflowSuggestion` / MCP handler validation: if `action_type == "transition_status"`, enforce `target_status` is a valid `BacklogStatus` value

**Cap & dedup:** `MaxActiveWorkflowSuggestions = 20`. Dedup is by exact `Recommendation` string. `AppendWorkflowSuggestion` returns `ErrDuplicateWorkflowSuggestion` / `ErrTooManyWorkflowSuggestions`.

**MCP tool call chain:**
```
suggest_workflow_action (server/mcp/tools_diagnose_actions.go:40)
  → resolveDiagnoseItemLink (validate caller is a diagnose session for this item)
  → Storage.AppendWorkflowSuggestion
      → Backlog.AppendWorkflowSuggestion (backlogstore/diagnose.go:46)
          → mutateWorkflowSuggestions (tx read-modify-write + PublishItemChanged)
```

## Q2: TransitionBacklogItemStatus RPC — Frontend Surface

**Proto:** `TransitionBacklogItemStatusRequest` has `item_id`, `target_status`, `expected_status`, `expected_updated_at`, `override_reason`.

**Frontend hook** (`web-app/src/lib/hooks/useBacklogService.ts`):
```ts
transitionStatus(id, toStatus, options?: { expectedStatus?, expectedUpdatedAt?, overrideReason? })
  → clientRef.current.transitionBacklogItemStatus({ ... }) → returns BacklogItem | null

archiveBacklogItem(id) → clientRef.current.archiveBacklogItem({ itemId: id }) → returns boolean

dismissWorkflowSuggestion(itemId, suggestionId) → void
```

All three are exposed in the `useBacklogService()` return type (lines 955–960 of useBacklogService.ts). `BacklogItemDetail.tsx` already destructures `archiveBacklogItem`, `unarchiveBacklogItem`, `dismissWorkflowSuggestion`, and `transitionStatus` from the hook (lines 151-154).

## Q3: BacklogItemPanel — Current Connections and What Is Missing

**Current state:**
- `BacklogItemPanel` only destructures `{ getBacklogItem }` from `useBacklogService()` (line 41).
- It reads live item data from the Redux store via `useAppSelector(selectBacklogItemById)`.
- It does **not** render `WorkflowSuggestionsSection` and has **no** mutation callbacks.
- It passes no `onDismiss` / `onApply` / `onTransition` callbacks anywhere.

**Where it appears in the review queue:**
```
review-queue/page.tsx
  → <SessionDetail backlogItemId={selectedSessionBacklogEntry?.itemId} ...>
      → <SessionDetailView backlogItemId={...}>
          → <BacklogItemPanel backlogItemId={backlogItemId} sessionId={session.id} />
```

**What is needed:**
To show workflow suggestions with Apply/Dismiss in `BacklogItemPanel`, the component needs to:
1. Destructure `dismissWorkflowSuggestion`, `transitionStatus`, and `archiveBacklogItem` from `useBacklogService()` — no prop-threading needed since the hook is called locally.
2. Import and render `WorkflowSuggestionsSection` with the extended `onApply` callback.
3. Add an Apply confirm modal (using `ModalFrame`) inline — the same pattern GateVerdictBox uses for its skip-gate confirm.

There is **no prop-threading problem**: `useBacklogService()` is a React hook callable anywhere in the tree. `BacklogItemPanel` can call it independently and get the same client. This is consistent with how `BacklogItemDetail` uses it.

## Q4: Architecture Disposition

**Clean extension verdict: Yes**, with one caveat.

`WorkflowSuggestionsSection` currently only has `onDismiss`. Adding `onApply` as a second optional callback keeps the interface additive and does not break `BacklogItemDetail` (it passes `undefined`/no onApply). The component is small (57 lines) and self-contained.

The main architectural question is whether the Apply confirm modal lives *inside* `WorkflowSuggestionsSection` or in each caller (`BacklogItemDetail`, `BacklogItemPanel`). The existing pattern (GateVerdictBox, BacklogBulkActions) is to keep the modal co-located with the button that triggers it. Given that `WorkflowSuggestionsSection` is the component that owns the Apply button, the modal should live there. This avoids duplicating modal state in both callers.

**Violations / debt this avoids:**
- No new feature flag is needed for the Apply button itself; it piggybacks on `DIAGNOSE_SESSION_PANEL_FLAG` which already gates the entire section.
- `BacklogItemPanel` calling `useBacklogService()` for mutations is consistent with its existing pattern for `getBacklogItem`.
- `WorkflowSuggestionsSection` does not need to know about the whole `BacklogItem`'s archival state; `transitionStatus` / `archiveBacklogItem` are enough for the two target-status paths (done → `archiveBacklogItem` for abandoned/archived; status transition for in-progress/ready → `transitionStatus`).

**Risk:** The proto `WorkflowSuggestion.target_status` field (new field 7) is additive and backward-compatible. The JSON column `WorkflowSuggestionData.TargetStatus` is also additive; rows without it decode with empty string (safe — the UI can treat empty as "no auto-apply"). The tool schema golden test (`server/mcp/tool_schema_golden_test.go:120`) will need its hash updated for `suggest_workflow_action`.

## Q5: Event-Command-Policy Table — Apply-Suggestion Flow

| Step | Actor | Event / Command | Handler | Side Effects |
|---|---|---|---|---|
| 1 | Diagnose agent | `suggest_workflow_action` MCP call with `action_type=transition_status`, `recommendation`, `target_status` | `tools_diagnose_actions.go:suggestWorkflowAction` | `AppendWorkflowSuggestion` → `WorkflowSuggestions` JSON column updated; `ChangeItemUpdated` published; streaming watch delivers card to UI |
| 2 | Operator (UI) | Clicks Apply on suggestion card in `WorkflowSuggestionsSection` | Local `useState(showApplyConfirm)` → `ModalFrame` shown | None yet |
| 3 | Operator (UI) | Confirms in modal | `handleApply(suggestionId, targetStatus)` | Calls either `transitionStatus(itemId, targetStatus)` (for `ready`/`in_progress`/`done` etc.) or `archiveBacklogItem(itemId)` (for `archived`/`abandoned`) via `useBacklogService`; on success calls `onDismiss(itemId, suggestionId)` to mark suggestion consumed |
| 4 | Server (RPC) | `TransitionBacklogItemStatus` or `ArchiveBacklogItem` | `server/services/backlogsvc/` | Status change persisted; `ChangeItemUpdated` published; streaming watch updates all panels |
| 5 | Streaming watch | `ChangeItemUpdated` event | `backlogItemsSlice` Redux reducer | `BacklogItemPanel` and `BacklogItemDetail` both re-render with new status |

**Policy for target_status routing (Apply handler):**
- `target_status` ∈ `{archived, abandoned}` → call `archiveBacklogItem(itemId)`, then dismiss suggestion
- `target_status` ∈ `{ready, in_progress, done, idea, blocked}` → call `transitionStatus(itemId, targetStatus)`, then dismiss suggestion
- Empty `target_status` (operator_note / set_config action types) → Apply button not shown for these; Dismiss only

## Summary of Changes Required

### Backend (additive, no migrations needed)

| File | Change |
|---|---|
| `session/domain/backlogdto/backlog_workflow_suggestion_data.go` | Add `TargetStatus string \`json:"target_status"\`` to `WorkflowSuggestionData` |
| `proto/session/v1/backlog.proto` | Add `string target_status = 7` to `WorkflowSuggestion` message |
| `server/mcp/tools_diagnose_actions.go` | Add optional `target_status` string param; validate when `action_type == "transition_status"` |
| `server/mcp/tool_schema_golden_test.go` | Update hash for `suggest_workflow_action` |
| `gen/` (proto output) | Regenerated via `make proto-gen` |

### Frontend

| File | Change |
|---|---|
| `web-app/src/components/backlog/detail/WorkflowSuggestionsSection.tsx` | Add `onApply?: (itemId, suggestionId, targetStatus) => Promise<void>` prop; add Apply button for suggestions with `targetStatus != ""`; add confirm `ModalFrame` state |
| `web-app/src/components/backlog/BacklogItemPanel.tsx` | Destructure `dismissWorkflowSuggestion`, `transitionStatus`, `archiveBacklogItem` from `useBacklogService()`; import and render `WorkflowSuggestionsSection` |
| `web-app/src/lib/hooks/useBacklogService.ts` | Map `WorkflowSuggestion.targetStatus` from proto field 7 (line ~790) |
| `web-app/src/components/backlog/BacklogItemDetail.tsx` | No change needed (onApply defaults to undefined; existing Dismiss-only behaviour preserved) |
