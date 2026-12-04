# Implementation Plan: Agent Open File in UI

## Architecture Decision

Use the existing **EventBus → WatchSessions stream** pattern. The MCP tool publishes a new typed event `EventUINavigateFile`; the frontend receives it via the already-open `WatchSessions` ConnectRPC stream and calls `bridge.jumpTo` + `tree.revealPath`. No new RPC endpoint needed.

## Implementation Phases

### Phase 1 — Backend event infrastructure

**1a. `pkg/events/types.go`**  
- Add `EventUINavigateFile EventType = "session.ui_navigate_file"` constant
- Add two fields to `Event` struct: `FilePath string` and `FileLine int32` (after `WorkflowPayload`)
- Add constructor:
  ```go
  func NewUINavigateFileEvent(sessionID, filePath string, fileLine int32) *Event {
      return &Event{
          Type:      EventUINavigateFile,
          Timestamp: time.Now(),
          SessionID: sessionID,
          FilePath:  filePath,
          FileLine:  fileLine,
      }
  }
  ```

**1b. `proto/session/v1/events.proto`**  
- Add message:
  ```protobuf
  message UINavigateFileEvent {
    string session_id = 1;
    string path = 2;
    int32 line = 3;
  }
  ```
- Add to `SessionEvent.oneof event`:
  ```protobuf
  UINavigateFileEvent ui_navigate_file = 12;
  ```
- Run `make proto-gen` to regenerate Go bindings

**1c. `server/services/sessionstream/event_converter.go`**  
- Add case in `convertEventToProto`:
  ```go
  case events.EventUINavigateFile:
      protoEvent.Event = &sessionv1.SessionEvent_UiNavigateFile{
          UiNavigateFile: &sessionv1.UINavigateFileEvent{
              SessionId: event.SessionID,
              Path:      event.FilePath,
              Line:      event.FileLine,
          },
      }
  ```

### Phase 2 — MCP tool

**2a. `server/mcp/tools_ui.go`** (new file)  
```go
// Package mcp — uiModule registers UI-navigation tools.
package mcp

import (
    "context"
    "strings"
    
    mcpgo "github.com/mark3labs/mcp-go/mcp"
    mcpserver "github.com/mark3labs/mcp-go/server"
    "github.com/tstapler/stapler-squad/pkg/events"
    "github.com/tstapler/stapler-squad/session"
)

type uiHandlers struct {
    store    session.InstanceStore
    eventBus *events.EventBus
}

func newUIModule(store session.InstanceStore, bus *events.EventBus) ToolModule {
    return &uiHandlers{store: store, eventBus: bus}
}

// +api: session:open-file-in-ui
func (h *uiHandlers) Register(s *mcpserver.MCPServer) {
    tool := mcpgo.NewTool("open_file_in_ui",
        mcpgo.WithDescription("Opens a file in the web UI's Files pane for the specified session. "+
            "Call this after producing a file (mockup, report, screenshot) so the user can review it immediately. "+
            "The UI switches to the Files tab and scrolls to the target line if provided."),
        mcpgo.WithString("session_id",
            mcpgo.Required(),
            mcpgo.Description("ID of the session whose UI should navigate to the file"),
        ),
        mcpgo.WithString("path",
            mcpgo.Required(),
            mcpgo.Description("Workspace-relative or absolute path to the file to open"),
        ),
        mcpgo.WithNumber("line",
            mcpgo.Description("1-based line number to scroll to (omit or pass 0 for no specific line)"),
        ),
    )
    s.AddTool(tool, h.openFileInUI)
}

func (h *uiHandlers) openFileInUI(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
    sessionID, _ := req.Params.Arguments["session_id"].(string)
    path, _ := req.Params.Arguments["path"].(string)
    
    if sessionID == "" {
        return mcpgo.NewToolResultErrorf("session_id is required"), nil
    }
    if path == "" || strings.ContainsRune(path, 0) {
        return mcpgo.NewToolResultErrorf("path is required and must not contain null bytes"), nil
    }
    
    // Validate session exists (read-only lookup, no write side-effect)
    if _, err := h.store.FindSessionByID(ctx, sessionID); err != nil {
        return mcpgo.NewToolResultErrorf("session %q not found: %v", sessionID, err), nil
    }
    
    var line int32
    if v, ok := req.Params.Arguments["line"]; ok {
        if f, ok := v.(float64); ok && f > 0 {
            line = int32(f)
        }
    }
    
    if h.eventBus != nil {
        h.eventBus.Publish(events.NewUINavigateFileEvent(sessionID, path, line))
    }
    return mcpgo.NewToolResultText("navigating to " + path), nil
}
```

**2b. `server/mcp/tool_modules.go`**  
Add to `defaultToolModules` after the existing modules:
```go
mods = append(mods, newUIModule(d.store, d.eventBus))
```

### Phase 3 — Frontend

**3a. `web-app/src/lib/hooks/useSessionService.ts`**  
- Add `onNavigateFile?: (sessionId: string, path: string, line: number) => void` to the options interface
- Store as ref: `const onNavigateFileRef = useRef(onNavigateFile)`; keep synced in effect
- Add case in `handleSessionEvent`:
  ```typescript
  case "uiNavigateFile": {
    const { sessionId, path, line } = event.event.value;
    onNavigateFileRef.current?.(sessionId, path, line ?? 0);
    break;
  }
  ```

**3b. `web-app/src/components/sessions/FilesTab.tsx`**  
In `BufferedFilesTab` (the `files:viewer-v2` path):
- Accept `onNavigateFile` callback prop (from parent session detail)
- Inside `useEffect` wired to the callback: call `bridge.jumpTo(path, line || 1, { pinned: false, source: "agent" })` and `fileTreeRef.current?.revealPath(path)`
- Also emit a tab-switch signal (the existing `setActiveTab` / `navigateTo("files")` mechanism used by cross-panel navigation)

**3c. Session detail page** (wherever `FilesTab` and `useSessionService` are composed):
- Pass `onNavigateFile: (sid, path, line) => { if (sid !== sessionId) return; /* switch tab + call FilesTab */ }` to `useSessionService`
- Wire the callback through to `FilesTab`

### Phase 4 — Feature flag

**4a.** Register `ui:agent-file-open` in `server/services/flagsvc/` following existing flag spec pattern.  
**4b.** Pass the flag as an `enabled func() bool` to `newUIModule`; if off, the tool returns `ErrUnavailable`.  
**4c.** Frontend: guard the `case "uiNavigateFile":` callback behind the same flag (read via the existing flag hook).

### Phase 5 — Registry, tests, Bazel

**5a. `docs/registry/features/agent-open-file-in-ui.json`**  
New feature registry entry with `tested: false` → flip to `true` once tests land.

**5b. `server/mcp/tools_ui_test.go`** (new file)  
- Table-driven test: empty session ID → error; session not found → error; valid call → event published with correct type/sessionID/path/line; eventBus nil → no panic, success returned.

**5c. `web-app/src/lib/hooks/useSessionService.test.ts`**  
- Add test: mock `WatchSessions` stream emitting `uiNavigateFile` event → `onNavigateFile` callback called with correct args.

**5d.** `make gazelle` after adding the new Go file.  
**5e.** `make registry-generate` to update feature registry.

## Effort Estimate

| Phase | Work |
|-------|------|
| 1 — Event infra | proto + Go event types + converter + proto-gen |
| 2 — MCP tool | tools_ui.go + tool_modules.go entry |
| 3 — Frontend | useSessionService + FilesTab + session detail wiring |
| 4 — Feature flag | flag spec + tool gate + frontend guard |
| 5 — Registry + tests + Bazel | unit tests + registry JSON + make gazelle |

## Open Questions

- Should the tool also work for the LegacyFilesTab render path (flag off)? The legacy path uses simple `useState` selection; it only selects a path, doesn't support line-level scrolling. Recommend: implement for the BufferedFilesTab path only; legacy path logs a debug message and skips `jumpTo` gracefully.
- Should LegacyFilesTab be explicitly excluded or silently ignored? Recommend silent ignore (the tab will still switch, file will be selected, but no line scroll).
- Should `open_file_in_ui` auto-reveal absolute paths outside the worktree (e.g., `~/.nkp-work/design/`)? The Files pane's `FileTree` is rooted at the session's working directory. Absolute paths outside the root won't appear in the tree. Recommend: tool succeeds, `jumpTo` is called, but `revealPath` will silently not find the node. Document this limitation; a follow-on could add "external file" support to the Files pane.
