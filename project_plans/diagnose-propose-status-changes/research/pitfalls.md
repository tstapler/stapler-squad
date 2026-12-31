# Pitfalls: Diagnose & Nudge — Propose Status Changes

Research date: 2026-12-20

---

## 1. Golden test `tool_schema_golden_test.go` — schema change breaks CI immediately

**Location:** `server/mcp/tool_schema_golden_test.go`

The test `TestNewCore_should_RegisterByteIdenticalToolDefinitions` SHA-256-hashes every tool's wire-serialized definition (name, description, input schema). Any change to `suggest_workflow_action`'s parameters — adding `target_status`, changing a description, adding an enum — changes the hash and fails `TestNewCore_should_RegisterByteIdenticalToolDefinitions` with a diff between the old and new hash.

**What to do:** After adding `target_status` to `registerSuggestWorkflowActionTool`, run the test once with `-update` or simply let it fail, copy the new hash from the failure message, and update the `"suggest_workflow_action"` entry in `wantToolDefinitionHashes`. This is a one-line change required for every tool schema edit. It also signals a protocol break to agents already using the tool, so the description text should explicitly document the new optional field.

---

## 2. `TransitionBacklogItemStatus` CAS guard — stale data causes spurious rejections

**Location:** `proto/session/v1/backlog.proto` lines 957–967; `server/services/backlogsvc/backlog_service_lifecycle.go` lines 990–1065

`TransitionBacklogItemStatus` accepts an optional `expected_status` / `expected_updated_at` CAS guard. When both are absent the write is unconditional. When both are present and the item has been updated since the UI loaded, the write returns an error (the storage layer's precondition check rejects it).

The UI for the Apply button will render workflow suggestions from the last `WatchBacklogItems` push. If:
- The operator stalls on the confirmation dialog,
- Another agent or automated process updates the item in the interim,
- `updated_at` advances,

then the Apply call fails with a CAS conflict.

**Recommended handling:** Send the Apply RPC with `expected_status` set (from the item data the UI has) but **omit `expected_updated_at`**; the server accepts a status-only precondition and re-reads to confirm the status hasn't moved. This is exactly `Unconditional: false` with just `ExpectedStatus`, which the lifecycle code handles at lines 1028–1037. If the status has already moved to the desired target, the `CanTransition` check will return a graph error — the UI should interpret a `CodeFailedPrecondition` response with "invalid transition" as "the item already moved; refresh and re-evaluate." Avoid showing the conflict as a hard error; show a toast and re-fetch the item.

---

## 3. `workflow_suggestions` JSON column — adding `target_status` is backward-compatible, but nil handling must be explicit

**Location:** `session/domain/backlogdto/backlog_workflow_suggestion_data.go`; `session/backlogstore/diagnose.go`

The `WorkflowSuggestionData` struct is JSON-encoded into the `workflow_suggestions` column. Go's `encoding/json` omits zero-value fields on marshal unless they are pointers; `json.Unmarshal` leaves unknown fields silently and zero-initializes missing ones.

Adding a `TargetStatus string` field (or `*string` for optional) is therefore backward-compatible:
- **Old rows** (no `target_status` key): unmarshal gives `TargetStatus == ""` or `nil`. `ParseWorkflowSuggestions` does not validate field presence — a missing `target_status` just means "no proposal."
- **New rows**: round-trip cleanly.

**Risk:** If `target_status` is a plain `string` (not a pointer), every existing suggestion will have `TargetStatus == ""`, which the UI should treat as "no Apply button." Use an empty-string sentinel or a `*string` pointer to distinguish "unset" from "explicitly empty." A pointer (`*string`) is the cleaner design but requires a proto representation too — in the proto, an `optional string target_status = N` field (proto3 optional) maps cleanly.

There is no migration needed: `mutateWorkflowSuggestions` reads, modifies, and writes the full JSON array in one transaction, so the new field is emitted on the next write to any existing item and silently absent on reads before that.

---

## 4. `ArchiveBacklogItem` vs `TransitionBacklogItemStatus` for `target_status=archived` — not interchangeable

**Location:** `server/services/backlogsvc/backlog_service_lifecycle.go` lines 576–613 (ArchiveBacklogItem), 990–1118 (TransitionBacklogItemStatus)

They are semantically different:

| Property | `ArchiveBacklogItem` | `TransitionBacklogItemStatus` to `archived` |
|---|---|---|
| CAS guard | None (unconditional) | Optional `expected_status`/`expected_updated_at` |
| Session cleanup | Yes — calls `commitAndPushItemWorktrees`, then `cleanupItemWorktrees`, then `archiveItemWorkSessions` (kills live tmux panes) | Same `BeforeCommit` path only for `done`; archival path in `GatedTransition` triggers `CleanupTerminalItem` indirectly via subscriber |
| Workflow-engine gate | `GatedArchive` — uses a pinned `CallerOperatorArchiveRPC` caller spec | `GatedTransition` — uses `ResolveTransitionCaller(ctx)`, which is the authenticated RPC caller |
| `noarchivedrevival` guard | Exempt (explicit user action) | Standard — passes through `IsArchived()` check |

**Recommendation:** For `target_status=archived`, use `ArchiveBacklogItem`. It correctly triggers the full cleanup pipeline (commit/push/kill). Using `TransitionBacklogItemStatus` to reach `archived` would skip the `commitAndPushItemWorktrees` step (which only runs on `done`) and may leave dangling tmux panes — the same bug that caused the 2026-07-29 OOM. The Apply button on the UI should branch on `target_status`: call `ArchiveBacklogItem` for `archived`, and `TransitionBacklogItemStatus` for all other statuses (`done`, `ready`, `idea`, etc.).

---

## 5. jscpd duplication gate — shared confirm modal must be a named component, not inline

**Location:** `web-app/.jscpd.json` (threshold: 0.14%, minLines: 20, minTokens: 200)

The existing `ModalFrame`-based confirm flow in `DeleteSessionConfirmModal.tsx` is ~40 lines. If a similar "Apply suggestion" confirm modal is pasted inline into both `WorkflowSuggestionsSection.tsx` and `BacklogItemPanel.tsx`, jscpd will detect the duplicate block (both > 20 lines / 200 tokens) and fail `bun run lint:duplicates` — which is a blocking CI gate.

**Recommended approach:** Extract the confirm dialog into a single shared component, e.g. `web-app/src/components/backlog/detail/ApplySuggestionConfirmModal.tsx`, and import it into both `WorkflowSuggestionsSection` and `BacklogItemPanel`. This follows the same pattern as `DeleteSessionConfirmModal`: one focused component, imported where needed. The shared component takes `targetStatus`, `recommendation`, `onCancel`, and `onConfirm` props. Neither caller owns the modal logic.

The `+feature:` annotation at the top of `WorkflowSuggestionsSection.tsx` reads `backlog:workflow-suggestions`; the new shared modal should carry the same annotation so the feature registry stays consistent.

---

## 6. Feature flag toggled mid-operation — `diagnose-session-panel` guard

**Location:** `web-app/src/lib/backlog/sessionKind.ts` (flag constant `DIAGNOSE_SESSION_PANEL_FLAG = "diagnose-session-panel"`); `web-app/src/components/backlog/detail/WorkflowSuggestionsSection.tsx` (reads `useFeatureFlag`)

`WorkflowSuggestionsSection` reads the flag on every render via `useFeatureFlag`. If the flag is turned off after the user has already opened the confirmation modal (the ModalFrame is mounted), the section will return `null` on the next re-render triggered by the flag update, unmounting the modal mid-operation. This will silently cancel the Apply flow without error feedback.

There are two risk moments:
1. **During the confirmation dialog:** modal is open, flag flips off → modal unmounts, no RPC was sent, user sees nothing. Impact: low — worst case is a silent cancel.
2. **During the RPC call:** Apply was clicked and the RPC is in-flight, flag flips off → section unmounts, React may call cleanup and state updates on an unmounted component. Impact: medium — could log a React warning but the RPC will still complete on the server side. The status change will apply even though the UI feedback is gone.

**Recommended mitigation:** Latch the "in-flight" state at the moment Apply is clicked so the modal stays mounted until the RPC resolves, regardless of flag state changes in between. A local `const [applying, setApplying] = useState(false)` guard that prevents the early return when `!enabled && applying` handles both cases. This is consistent with the existing `dismissedLocally` state pattern already in `WorkflowSuggestionsSection`.
