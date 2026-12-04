# Research: Agent Open File in UI

## Codebase Findings

### Files Pane Architecture

**FilesTab** (`web-app/src/components/sessions/FilesTab.tsx`):
- Two render paths gated on `files:viewer-v2` flag:
  - **BufferedFilesTab** (flag on): uses `useFilesV2` composable hook with `useOpenBuffers`, `useEditorBridge`, `useBufferFreshness`
  - **LegacyFilesTab** (flag off): simpler `useState`-based file selection

**Navigation entry points (already exist):**
- `bridge.jumpTo(path, line, { pinned, source })` — programmatic "go to file at line"; sets `pendingReveal` on the reducer; `useEditorBridge` fires `editor.handle.gotoLine(line)` when the editor mounts
- `fileTreeRef.current?.revealPath(path)` — expands ancestors in `react-arborist`, scrolls to node
- Deep link: `?file=<path>&line=<n>` query param, read once on mount via `useFilesDeepLink`
- Cross-panel: `useFilesDeepLink` watches `initialSelectedPath` changes → `tree.current?.revealPath`

The chain **jumpTo → pendingReveal → gotoLine** is already production-proven. This feature uses it.

### Event Bus Architecture

**Transport:** ConnectRPC server-streaming (`WatchSessions` RPC). `SessionEvent` proto wraps a `oneof event` field.

**Current `SessionEvent.oneof` fields** (`proto/session/v1/events.proto`):
```
1: session_created
2: session_updated
3: session_deleted
6: user_interaction
7: session_acknowledged
8: approval_response
9: notification
11: remote_health_changed
```
Fields 4, 5, 10 are absent/reserved. **Field 12 is next available.**

**Internal event struct** (`pkg/events/types.go`): `events.Event` has `Type EventType`, `SessionID string`, plus payload fields per event type (e.g., `NotificationTitle`, `BacklogItemPayload`, `RemoteHealthPayload`). New field pair `FilePath string` + `FileLine int32` follows the established pattern.

**Event conversion** (`server/services/sessionstream/event_converter.go`): One `switch` on `event.Type`, one new `case events.EventUINavigateFile:`.

**Frontend consumer** (`web-app/src/lib/hooks/useSessionService.ts`): `handleSessionEvent` has a `switch (event.event.case)` block (~line 1107). New `case "uiNavigateFile":` calls a callback.

### MCP Tool Architecture

**ToolModule pattern** (`server/mcp/tool_modules.go`):
```go
type ToolModule interface {
    Register(s *mcpserver.MCPServer)
}
```
`defaultToolModules(d coreDeps)` returns the ordered slice. Each new family = new file + one entry in the slice.

**coreDeps** carries: `store`, `svc`, `sbMgr`, `storage`, `eventBus *events.EventBus`, `backlogEnabled`, `autoReopener`, `backlogSvc`, `liveCheck`, `cfg`.

**eventBus usage pattern** (from `tools_goal.go`, `tools_diagnose.go`):
```go
if h.eventBus != nil {
    h.eventBus.Publish(events.NewXxxEvent(...))
}
```
Nil-guarded so the tool still works in stdio/test contexts where eventBus is nil — it just silently skips the event.

**Transport coverage:** Both stdio (`RunServer`) and HTTP (`NewHTTPHandler`) call `NewCore`, which calls `defaultToolModules`. A tool registered there is available on both transports automatically.

### Feature Flag Pattern

Existing flags in `server/services/flagsvc/`: flags are registered as specs and consulted via `flag.Bool()`. Tools that need to be gated use a `enabled func() bool` closure passed at construction (e.g., `newBacklogModules`, `newClaimModule`, `newFlowModule`). For the Files tab v2 path, the `files:viewer-v2` flag already gates the BufferedFilesTab rendering.

This feature needs its own flag (`ui:agent-file-open`) so the MCP tool can be enabled/disabled without a restart and so the frontend event handler can guard against receiving the event when the feature is off.

### Session Validation

The existing `store.FindSessionByID(sessionID)` pattern is used in many tool handlers (e.g., `tools_lifecycle.go`) to validate that the target session exists before acting. The same pattern applies here.

### Path Security

The MCP tool publishes path as opaque UI metadata — no server-side file I/O. The frontend's `SessionService.getFileContent` RPC, called when the user views a file, already enforces path containment server-side via `fsops.ResolveContained`. Risk from an adversarial `path` in the navigation event is limited to a UI navigation to a non-existent node (benign error). Still, the tool should reject empty paths and paths containing null bytes to prevent malformed events.

### Registry

New backend RPC tool `open_file_in_ui` needs a row in the feature registry JSON under `docs/registry/features/`. Run `make registry-generate` after adding the `// +api:` marker.

## Key Files

| File | Change |
|------|--------|
| `pkg/events/types.go` | Add `EventUINavigateFile` const; add `FilePath string`, `FileLine int32` to `Event` struct; add `NewUINavigateFileEvent` constructor |
| `proto/session/v1/events.proto` | Add `UINavigateFileEvent` message; add `ui_navigate_file = 12` to `SessionEvent.oneof` |
| `server/services/sessionstream/event_converter.go` | Add `case events.EventUINavigateFile:` |
| `server/mcp/tools_ui.go` | New file: `uiHandlers` struct, `open_file_in_ui` tool, `newUIModule` constructor |
| `server/mcp/tool_modules.go` | Add `newUIModule(d.store, d.eventBus)` to `defaultToolModules` |
| `web-app/src/lib/hooks/useSessionService.ts` | Add `onNavigateFile` callback, `case "uiNavigateFile":` handler |
| `web-app/src/components/sessions/FilesTab.tsx` | Wire `onNavigateFile` → `bridge.jumpTo` + `tree.revealPath` + tab switch |
| `docs/registry/features/agent-open-file-in-ui.json` | New feature registry entry |
| `server/mcp/tools_ui_test.go` | Unit test for the tool handler |
| `web-app/src/lib/hooks/useSessionService.test.ts` | Test for the new event case |

## Alternatives Considered

**Alternative A: Session-scoped SSE / push endpoint** — A dedicated `/api/sessions/:id/navigate` REST endpoint that the agent POSTs to, triggering a push to the browser. More complex, requires a new authenticated route, doesn't reuse the existing event bus. Rejected in favor of the event bus pattern.

**Alternative B: URL-based deep link returned in tool response** — The tool returns a `?file=<path>&line=<n>` URL that the user copies to the browser. No real-time navigation; user still has to click. Rejected — doesn't meet "click straight to file" UX goal.

**Alternative C: Reuse NotificationEvent with metadata** — Pack the file path into `NotificationMetadata` on a toast notification. Fragile (toast timeout, no guaranteed delivery to Files pane). Rejected in favor of a typed event.
