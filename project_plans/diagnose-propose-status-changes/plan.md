# Implementation Plan: Diagnose & Nudge — Propose Status Changes

## Domain Glossary

| Term | Definition |
|---|---|
| `WorkflowSuggestionData` | Go DTO (`session/domain/backlogdto/backlog_workflow_suggestion_data.go`) persisted in the JSON `workflow_suggestions` column on backlog_items. Gains a `TargetStatus string` field. |
| `WorkflowSuggestion` | Proto message (`proto/session/v1/backlog.proto` line ~183). Gains `optional string target_status = 7`. |
| `StatusChangeConfirmModal` | New React component wrapping `ModalFrame role="alertdialog"`. Renders agent recommendation, item title, proposed status, Cancel and status-specific Confirm buttons. |
| `suggest_workflow_action` | Existing MCP tool (`server/mcp/tools_diagnose_actions.go`) that lets diagnose sessions record suggestions. Gains a `target_status` parameter. |
| CAS guard | The `expected_status` + `expected_updated_at` precondition on `TransitionBacklogItemStatus` that prevents concurrent overwrite. CAS failure returns a stale-status error the UI must surface. |
| Apply flow | UI sequence: Apply click → `StatusChangeConfirmModal` opens → user confirms → `TransitionBacklogItemStatus` or `ArchiveBacklogItem` RPC → on success, `DismissWorkflowSuggestion` → card removed. |

---

## Tech Debt Disposition

The touched area (`WorkflowSuggestionsSection`, `BacklogItemPanel`, `tools_diagnose_actions.go`) is not a known hotspot. The `WorkflowSuggestion` proto message currently has no structured output field (all suggestions are free-text), which is the gap being closed. The disposition is **Extend as-is**: the existing `WorkflowSuggestionData` struct and proto message are stable and straightforwardly extended with one new field. No SOLID violations are introduced or deepened. The existing `WorkflowSuggestionsSection → dismiss-only` design is intentionally extended to `dismiss-or-apply`.

---

## Risk Controls

| Risk | Mitigation |
|---|---|
| `ArchiveBacklogItem` bypassed for `archived` target | Explicit branch in Apply flow: `targetStatus === "archived"` → call `archiveBacklogItem`, never `transitionStatus`. Covered by unit test + Go test. |
| CAS guard failure causes silent data loss | Modal stays open, inline error rendered, suggestion NOT dismissed. User must decide. |
| `dismissible` race during in-flight RPC | Set `dismissible={false}` on `ModalFrame` while RPC is pending; restore to `true` after. |
| Golden test hash not updated | Plan explicitly includes T1.4 as a blocking task before E1 merges. |
| jscpd duplication gate fires on duplicate inline confirm | Extract `StatusChangeConfirmModal` as a named component in its own file; both `BacklogItemDetail` and `BacklogItemPanel` import the same component via `WorkflowSuggestionsSection`. |
| `target_status` from agent is an unknown slug | MCP handler validates via `domain.BacklogStatusFromString`; rejects with tool error on unknown value. |
| Suggestions not in `BacklogItemPanel` stream | Data already flows via existing `BacklogItem` stream through `useBacklogService` — no new subscription needed. |

---

## Epic 1 — Backend: `target_status` field on `WorkflowSuggestion`

**Goal**: The `suggest_workflow_action` MCP tool accepts and persists `target_status`; the proto message, Go DTO, and tool registration expose it. AC-1, AC-9, AC-10 (Go side).

### Story 1.1 — Add `TargetStatus` to Go DTO

**File**: `session/domain/backlogdto/backlog_workflow_suggestion_data.go`

**Task T1.1a** (backend, 0.5h): Add `TargetStatus string \`json:"target_status,omitempty"\`` to `WorkflowSuggestionData` struct.

No ent migration needed: the field is embedded in the JSON `workflow_suggestions` column. Old rows that don't have the key deserialise with an empty string — safe.

### Story 1.2 — Add `target_status` to proto

**File**: `proto/session/v1/backlog.proto` — `WorkflowSuggestion` message

**Task T1.2a** (backend, 0.5h): Add `optional string target_status = 7;` to `WorkflowSuggestion`. Run `make proto-gen`. Confirm `gen/` output includes `TargetStatus *string` in the Go struct and `targetStatus?: string` in the TS type.

Field number 7 is the next available after `dismissed = 6` (confirmed in build-vs-buy research).

### Story 1.3 — MCP tool: accept and validate `target_status`

**File**: `server/mcp/tools_diagnose_actions.go`

**Task T1.3a** (backend, 1h): In `registerSuggestWorkflowActionTool`:
1. Add `target_status` as an optional `string` property to the tool's JSON Schema (`description: "Machine-readable status to transition to: ready | queued | in_progress | review | done | archived. Required when action_type=transition_status."`, not `required`).
2. In the tool handler, extract `target_status` from args (empty string if absent).
3. If `target_status` is non-empty: call `domain.BacklogStatusFromString(targetStatus)` — if unknown, return a tool error `"unknown target_status value: %q"`.
4. Pass `TargetStatus: targetStatus` to `AppendWorkflowSuggestion`.

**Task T1.3b** (backend, 0.5h): Confirm `AppendWorkflowSuggestion` and its call chain through `Storage.AppendWorkflowSuggestion` → `EntRepository.AppendWorkflowSuggestion` reads from / writes to `WorkflowSuggestionData`. Add `TargetStatus` to the construction site in the handler.

### Story 1.4 — Golden test hash

**File**: `server/mcp/tool_schema_golden_test.go`

**Task T1.4a** (backend, 0.5h): Run `make lint` after T1.3a. The golden test will fail with the new computed hash. Update the expected hash. Confirm `make lint` is green.

This must land in the same PR as T1.3a to keep CI green.

### Story 1.5 — Go unit tests

**Task T1.5a** (test, 1h): In `server/mcp/` (or existing test file for `tools_diagnose_actions.go`):
- Test: calling `suggest_workflow_action` with valid `target_status=done` persists `TargetStatus="done"` in the stored suggestion.
- Test: calling with invalid `target_status=invalid_slug` returns a tool error.
- Test: calling without `target_status` persists `TargetStatus=""` (backward compat).

---

## Epic 2 — Frontend: Apply button + confirm modal

**Goal**: `WorkflowSuggestionsSection` shows an Apply button for actionable suggestions; clicking it opens `StatusChangeConfirmModal`; confirming calls the right RPC and dismisses the card. AC-2, AC-3, AC-4, AC-5, AC-10 (frontend side).

### Story 2.1 — TypeScript type mapping

**File**: wherever `WorkflowSuggestion` proto → TS is mapped (e.g. `web-app/src/lib/backlog-service.ts` or relevant type file)

**Task T2.1a** (frontend, 0.5h): Confirm the generated proto type includes `targetStatus?: string`. Map it in the client-side TS type / conversion function so components can read `suggestion.targetStatus`. If the field is optional in proto, default to `""` in the mapping.

### Story 2.2 — Apply button in `WorkflowSuggestionsSection`

**File**: `web-app/src/components/backlog/detail/WorkflowSuggestionsSection.tsx`

**Task T2.2a** (frontend, 1h):
1. Add `onApply?: (suggestion: WorkflowSuggestion) => void` prop to `WorkflowSuggestionsSection`.
2. In the suggestion card render: when `s.actionType === "transition_status" && s.targetStatus`, render an `<Apply>` button (`minHeight: 44px`) BEFORE the existing Dismiss button that calls `onApply(s)`.
3. When `onApply` is not provided or `targetStatus` is empty, the Apply button does not render — existing Dismiss-only behaviour is preserved.

### Story 2.3 — `StatusChangeConfirmModal` component

**File**: `web-app/src/components/backlog/detail/StatusChangeConfirmModal.tsx` (new file)

**Task T2.3a** (frontend, 2h): Create `StatusChangeConfirmModal`:

```tsx
interface StatusChangeConfirmModalProps {
  open: boolean;
  itemTitle: string;
  suggestion: WorkflowSuggestion;
  onConfirm: () => Promise<void>;  // caller triggers RPC
  onCancel: () => void;
}
```

Implementation:
- `ModalFrame role="alertdialog" size="md"` (handles wide recommendation text)
- `ModalHeading`: `Mark "{itemTitle}" as done?` / `Archive "{itemTitle}"?` based on `targetStatus`
- `ModalBlurb`: verbatim `suggestion.recommendation`
- Cancel button with `focus.initial` ref (initial focus on Cancel per UX research)
- Primary/danger Confirm button labelled `Mark as Done` / `Archive` / `Mark as {status}` per `targetStatus`
- Archive uses danger button style; others use primary style
- Local `busy: boolean` and `error: string` state
- `dismissible={!busy}` on ModalFrame
- On confirm: set `busy=true`, call `onConfirm()` (which is provided by the parent), catch errors → set `error=message`, restore `busy=false` and `dismissible=true`
- Error displayed above button row in `role="alert"` div: `"The item's status has already changed — it may have been updated by another action. Refresh to see the current state."` for CAS errors; generic message otherwise

### Story 2.4 — Wire apply flow in `WorkflowSuggestionsSection`

**File**: `web-app/src/components/backlog/detail/WorkflowSuggestionsSection.tsx`

**Task T2.4a** (frontend, 1.5h):
1. Add props: `onTransitionStatus: (itemId: string, targetStatus: string, expectedStatus: string, expectedUpdatedAt: string) => Promise<void>` and `onArchiveItem: (itemId: string) => Promise<void>` and `itemId: string`, `itemTitle: string`, `expectedStatus: string`, `expectedUpdatedAt: string`.
2. Local state: `pendingSuggestion: WorkflowSuggestion | null` and `modalOpen: boolean`.
3. `onApply` handler: set `pendingSuggestion = s`, `modalOpen = true`.
4. `StatusChangeConfirmModal` rendered at bottom of component: `open={modalOpen}`, `onCancel={() => { setModalOpen(false); setPendingSuggestion(null); }}`.
5. `onConfirm` callback (passed to modal): 
   - If `pendingSuggestion.targetStatus === "archived"`: call `onArchiveItem(itemId)`.
   - Otherwise: call `onTransitionStatus(itemId, targetStatus, expectedStatus, expectedUpdatedAt)`.
   - On success: call `onDismiss(pendingSuggestion.suggestionId)` to auto-dismiss the card.
   - On error: rethrow so the modal can display it.
6. Close modal + clear pending state on success (inside the success path).

**Note on CAS fields**: The caller (`BacklogItemDetail` or `BacklogItemPanel`) passes `expectedStatus` and `expectedUpdatedAt` from the live item stream. These values are current at the moment the modal was opened. A staleness window exists (item updated between modal open and confirm click), which the CAS guard on the server catches — the error message covers this.

### Story 2.5 — Wire in `BacklogItemDetail`

**File**: `web-app/src/components/backlog/detail/BacklogItemDetail.tsx` (or the page that hosts `WorkflowSuggestionsSection`)

**Task T2.5a** (frontend, 1h): Pass the new required props to `WorkflowSuggestionsSection`:
- `itemId`, `itemTitle`, `expectedStatus`, `expectedUpdatedAt` from the live `BacklogItem` stream.
- `onTransitionStatus` → `useBacklogService().transitionStatus(...)`.
- `onArchiveItem` → `useBacklogService().archiveBacklogItem(...)`.

### Story 2.6 — Frontend unit tests

**Task T2.6a** (test, 2h):
- `StatusChangeConfirmModal.test.tsx`: renders with recommendation text; Confirm button labelled "Mark as Done" for `targetStatus=done`; Confirm button labelled "Archive" for `targetStatus=archived`; Confirm button uses danger style for `archived`; Cancel closes modal without calling `onConfirm`; error message rendered when `onConfirm` rejects; `dismissible` is false while `onConfirm` is pending; initial focus is on Cancel button.
- `WorkflowSuggestionsSection.test.tsx` (extend existing): Apply button rendered only for `transition_status` + non-empty `targetStatus`; Apply button absent when `targetStatus` is empty; Apply button click opens `StatusChangeConfirmModal`.
- Mocks: mock `@/lib/nav` per nav-facade rule.

---

## Epic 3 — Review Queue: `BacklogItemPanel` integration

**Goal**: `BacklogItemPanel` renders `WorkflowSuggestionsSection` with full Apply/Dismiss flow so operators can act without leaving the review queue. AC-6, AC-7, AC-10.

### Story 3.1 — Extend `BacklogItemPanel`

**File**: `web-app/src/components/backlog/BacklogItemPanel.tsx`

**Task T3.1a** (frontend, 1.5h):
1. Destructure additional services from `useBacklogService()`: `dismissWorkflowSuggestion`, `transitionStatus`, `archiveBacklogItem`.
2. Render `WorkflowSuggestionsSection` below the existing content when `item.workflowSuggestions` has at least one active (non-dismissed) suggestion. Pass `itemId`, `itemTitle`, `expectedStatus`, `expectedUpdatedAt`, `onTransitionStatus`, `onArchiveItem`.
3. Gate this section behind the `diagnose-session-panel` feature flag (using the existing `useFeatureFlag(DIAGNOSE_SESSION_PANEL_FLAG)` pattern already used in `BacklogItemDetail`/`WorkflowSuggestionsSection`).

### Story 3.2 — Review queue badge indicator (AC-7)

**Approach** (chosen to avoid `ReviewItem` proto extension): Add a small dot/badge to the `BacklogItemPanel` toggle button when suggestions are pending. The toggle button is visible in the review queue's dense layout even when the panel is collapsed, giving the operator a signal before expanding.

**Task T3.2a** (frontend, 1h):
1. When `item.workflowSuggestions` has ≥1 active `transition_status` suggestion with a `targetStatus`, render a small notification dot (e.g. `•` or a 6px red circle) on the `BacklogItemPanel` toggle button via `aria-label` update and CSS overlay.
2. Dot is gated behind `diagnose-session-panel` feature flag (same as Story 3.1).

**Note**: A nav-level queue badge (affecting `ReviewQueueNavBadge`) requires a `ReviewItem` proto extension and is deferred as a follow-up item. The panel-level indicator satisfies AC-7's intent of "operator knows a decision is waiting" without requiring a separate proto change.

### Story 3.3 — `BacklogItemPanel` unit test

**Task T3.3a** (test, 1h): Add test: when item has an active `transition_status` suggestion with `targetStatus`, `WorkflowSuggestionsSection` is rendered inside `BacklogItemPanel`. When no active suggestions, the section is not rendered.

---

## Epic 4 — Feature Flag Gating

The `diagnose-session-panel` feature flag already exists. Stories 3.1–3.2 reference it. No new flag registration is needed; the Apply behaviour in `WorkflowSuggestionsSection` itself does not need separate gating because it only activates when `onApply` is provided — and callers only provide `onApply` when behind the flag. This is the **opt-in prop** pattern rather than an inline flag read.

---

## Migration Plan

No schema migration is needed. `workflow_suggestions` is a JSON text column (`backlog_items`); adding `TargetStatus` to `WorkflowSuggestionData` is additive — existing rows without the key deserialise to `TargetStatus=""`. The proto field is `optional string`, so existing clients that don't know about it will simply omit it.

**Backward compatibility**: A diagnose session that doesn't pass `target_status` produces a suggestion with `TargetStatus=""`. Such suggestions continue to show Dismiss-only in the UI (Apply button requires non-empty `targetStatus`). No data migration needed.

---

## Observability Plan

No new metrics or alerts are required for this feature. The existing `TransitionBacklogItemStatus` and `ArchiveBacklogItem` RPCs are already observable via standard ConnectRPC error/latency metrics. The `DismissWorkflowSuggestion` call after apply is a fire-and-forget dismissal with no new instrumentation needed.

If CAS failures become frequent (indicating concurrent status changes racing with pending suggestions), the existing RPC error counters will reflect it.

---

## Open Questions

None. All questions from requirements.md were resolved during research.

---

## Task Summary

| ID | Description | Category | Estimate |
|---|---|---|---|
| T1.1a | Add `TargetStatus` to `WorkflowSuggestionData` | backend | 0.5h |
| T1.2a | Add `target_status` proto field + proto-gen | backend | 0.5h |
| T1.3a | Add `target_status` param to MCP tool + validation | backend | 1h |
| T1.3b | Wire `TargetStatus` through `AppendWorkflowSuggestion` | backend | 0.5h |
| T1.4a | Update golden test hash | backend | 0.5h |
| T1.5a | Go unit tests for MCP tool | test | 1h |
| T2.1a | TS type mapping for `targetStatus` | frontend | 0.5h |
| T2.2a | Apply button in `WorkflowSuggestionsSection` | frontend | 1h |
| T2.3a | `StatusChangeConfirmModal` component | frontend | 2h |
| T2.4a | Wire apply flow in `WorkflowSuggestionsSection` | frontend | 1.5h |
| T2.5a | Wire new props in `BacklogItemDetail` | frontend | 1h |
| T2.6a | Frontend unit tests (modal + section) | test | 2h |
| T3.1a | `BacklogItemPanel` renders `WorkflowSuggestionsSection` | frontend | 1.5h |
| T3.2a | Panel toggle badge for pending suggestions | frontend | 1h |
| T3.3a | `BacklogItemPanel` unit test | test | 1h |

**Total estimated output cost**: ~16.5h of agent work across 15 tasks. No external blockers. No owner decisions required before implementation.

---

## Adversarial Review Notes

_Written inline as part of plan.md authoring — no subagent dispatched per session constraints._

**Potential gaps reviewed:**

1. **CAS fields availability in `BacklogItemPanel`**: The panel receives `backlogItemId` from `SessionDetail`. It calls `getBacklogItem` to fetch the item. `expectedStatus` and `expectedUpdatedAt` must come from the fetched `BacklogItem` proto, not be hardcoded. Plan T3.1a correctly sources them from the live item. ✓

2. **`dismissWorkflowSuggestion` availability in `BacklogItemPanel`**: Currently only `getBacklogItem` is destructured from `useBacklogService`. T3.1a explicitly adds the three new destructured values. ✓

3. **Archive routing**: plan explicitly gates `targetStatus === "archived"` → `archiveBacklogItem` with a unit test. ✓

4. **Golden test update sequence**: T1.4a is listed as a dependency of E1 and must land in same PR as T1.3a. ✓

5. **jscpd**: `StatusChangeConfirmModal` is a single shared component; both `BacklogItemDetail` and `BacklogItemPanel` consume it via `WorkflowSuggestionsSection`. No duplication. ✓

6. **Nav-badge (AC-7) scope**: The plan uses a panel toggle indicator instead of a `ReviewItem` proto extension. This satisfies the intent of AC-7 at lower cost. If the full nav-badge is later required, it's a follow-up tracked separately. This is an intentional scope choice, not a gap.

7. **Feature flag `dismissed` state latch**: T2.4a notes `dismissible={!busy}` in the modal. The `WorkflowSuggestionsSection` does not unmount during an in-flight apply because it lives in the DOM while the modal is open. The latched `busy` state prevents the user from triggering a second apply. ✓

8. **Empty `target_status` from proto**: `optional string` in proto3 means the field may be absent (nil pointer in Go, `undefined` in TS). Plan T2.1a explicitly defaults to `""` in TS mapping. `WorkflowSuggestionsSection` checks `s.targetStatus` for truthiness before rendering Apply. ✓
