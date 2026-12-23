# Stack Research: diagnose-propose-status-changes

## 1. Technology Versions

| Technology | Version |
|---|---|
| Go | 1.26.6 (go.mod) |
| buf (protobuf) | buf.build managed mode; `buf.gen.yaml` pins `connectrpc/go:v1.20.0` for the Connect plugin; protocolbuffers/go is unpinned (latest) |
| React | 19.0.0 (web-app/package.json) |
| Radix UI (Dialog) | `@radix-ui/react-dialog: ^1.1.15` — the same package used by `ModalFrame` |
| Bun (package manager) | 1.4.3 |

---

## 2. `target_status`: String vs Proto Enum

The existing status field on `BacklogItem` (proto field 3) is already a plain `string`, not a proto enum. `TransitionBacklogItemStatusRequest.target_status` (field 2) is likewise `string`. The domain constants in `session/domain/backlog.go` are Go `BacklogStatus` string constants (`"ready"`, `"queued"`, `"in_progress"`, `"review"`, `"pr_pending"`, `"done"`, `"archived"`), validated at the Go boundary rather than enforced by the wire type.

**Decision: add `target_status` as `string` on `WorkflowSuggestion`**, consistent with the existing `action_type` and `status` patterns. A proto enum would force a schema migration and a client regeneration cycle for no additional safety benefit given the existing boundary validation pattern.

---

## 3. JSON Marshaling for `workflow_suggestions`

The column is `backlog_items.workflow_suggestions TEXT` (ent schema: `session/ent/schema/backlog_item.go:132`, `Optional()`). The Go DTO is `[]backlogdto.WorkflowSuggestionData`, marshaled/unmarshaled via standard `encoding/json`:

- `ParseWorkflowSuggestions(raw string) []WorkflowSuggestionData` — `json.Unmarshal` into the slice.
- `mutateWorkflowSuggestions` reads → mutates → `json.Marshal` → `SetWorkflowSuggestions(string(payload))` in one SQLite transaction with `tx.BacklogItem.UpdateOneID`.

The struct uses standard Go json tags (`json:"suggestion_id"`, etc.). **No ent migration is needed** when adding a new field to `WorkflowSuggestionData`: the column is a free-form TEXT blob; SQLite will silently store the new JSON key and older code will just ignore it. The only "migration" is the Go struct and DTO change.

---

## 4. `AppendWorkflowSuggestion` Storage Path

Call chain:
```
MCP tool (server/mcp/tools_diagnose_actions.go)
  → Storage.AppendWorkflowSuggestion (session/storage.go:1629)
  → Backlog.AppendWorkflowSuggestion (session/backlogstore/diagnose.go:46)
  → mutateWorkflowSuggestions (diagnose.go:87)
     reads item.WorkflowSuggestions (raw TEXT)
     → ParseWorkflowSuggestions → []WorkflowSuggestionData
     → mutator appends new entry
     → json.Marshal → SetWorkflowSuggestions (ent builder)
     → tx.Commit()
  → PublishItemChanged (triggers real-time push to UI)
```

No ent schema change is required. Adding `TargetStatus string \`json:"target_status,omitempty"\`` to `WorkflowSuggestionData` and plumbing it through `AppendWorkflowSuggestion`'s caller is sufficient; existing rows without the key unmarshal with the zero value `""`.

---

## 5. Apply-Confirm Modal Pattern

**`ModalFrame`** (`web-app/src/components/ui/ModalFrame.tsx`) is the single modal surface. It wraps `@radix-ui/react-dialog` and adds placement, sizing, focus management, and aria roles. Key props for a confirm dialog:

```tsx
<ModalFrame
  onClose={onClose}
  role="alertdialog"   // for destructive/irreversible confirms
  size="sm"
  described                // when children include <ModalBlurb>
  dismissible={!isPending}
  testIds={{ panel: "apply-status-dialog", overlay: "apply-status-overlay" }}
>
  <ModalHeading>Apply status change</ModalHeading>
  <ModalBlurb>Move "{item.title}" to {targetStatus}?</ModalBlurb>
  <button onClick={handleApply} disabled={isPending}>Apply</button>
  <button onClick={onClose} disabled={isPending}>Cancel</button>
</ModalFrame>
```

**`ConfirmKillDialog`** (`web-app/src/components/sessions/ConfirmKillDialog.tsx`) is the closest existing pattern: it uses `ModalFrame` with a `triggerRef` for focus restore, busy-state guards on both buttons, and an inline error display. The `BoardCompleteConfirmDialog` (`web-app/src/components/sessions/BoardCompleteConfirmDialog.tsx`) is a simpler variant (no async error path) that also uses `ModalFrame`.

Both dialogs are **conditionally mounted** (`{open && <Dialog />}`) rather than using Radix's `open` prop directly, following the prevailing pattern in the codebase.

---

## 6. Feature Flag

The existing flag constant is `DIAGNOSE_SESSION_PANEL_FLAG` (imported in `WorkflowSuggestionsSection.tsx` from `@/lib/backlog/sessionKind`). The new Apply flow should be gated behind the same flag — no new flag needed.

---

## 7. Proto Conversion

The proto→DTO conversion for `WorkflowSuggestion` lives in the backlog item detail RPC handler. Adding `target_status` requires:
1. Add field 7 `string target_status = 7;` to `WorkflowSuggestion` in `proto/session/v1/backlog.proto`.
2. Add `TargetStatus string \`json:"target_status,omitempty"\`` to `backlogdto.WorkflowSuggestionData`.
3. Update the proto ↔ DTO conversion in the detail RPC handler (wherever `WorkflowSuggestion` messages are built from `WorkflowSuggestionData`).
4. Add `target_status` optional string param to `suggest_workflow_action` MCP tool registration and handler.
5. Validate `target_status` against `domain.ValidBacklogStatuses` (or the equivalent allow-list) at the MCP boundary.
6. Update `tool_schema_golden_test.go` hash for `suggest_workflow_action` after the tool schema changes.
