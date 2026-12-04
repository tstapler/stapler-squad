# Requirements: Agent Tool to Open File in Files Pane

**Item ID:** 7cc4426f-0d10-446e-883c-7bc8abd0b94d  
**Project:** agent-open-file-in-ui

## Problem Statement

Agents produce output files (HTML mockups, PNG screenshots, SPEC.md, reports) that the user wants to review quickly. Currently, the user must navigate the Files pane manually to find them. There is no way for an agent to programmatically direct the UI to open a specific file.

**Motivating case:** design iteration output under `~/.nkp-work/design/` — HTML mockups, PNG screenshots, SPEC.md that the agent just produced.

## Goal

Give the agent an MCP tool that opens a given file path, optionally at a line number, in the **Files pane** of its own session view in the web UI. The user can then click straight to the design docs, mockups, or reports without hunting for them.

## Scope

**In scope:**
- New MCP tool `open_file_in_ui` callable by any agent (stdio or HTTP transport)
- Accepts: session_id (string), path (string — workspace-relative or absolute), optional line (integer, 1-based)
- Backend publishes a lightweight UI-navigation event on the event bus
- Frontend receives the event via the existing `WatchSessions` stream and navigates the Files pane
- Files tab switches to foreground if another tab is active
- FileTree expands ancestor directories and scrolls to the target node
- Editor scrolls to the target line if `line` is provided

**Out of scope:**
- Creating, writing, or reading file content (that is existing `getFileContent` / `listFiles` RPC territory)
- Opening files in an external editor
- Navigating files in sessions other than the calling session

## Acceptance Criteria

1. The MCP tool `open_file_in_ui` is callable from both the stdio and HTTP MCP transports.
2. When called with a valid session ID and workspace-relative path, the web UI navigates the Files pane to that file within ~1 second of the tool call returning.
3. When called with an optional `line` parameter (1-based integer), the editor scrolls to and highlights that line.
4. If the Files tab is not currently active, the UI switches to it automatically.
5. The FileTree expands ancestor directories and scrolls the tree to show the target file node.
6. The tool call succeeds and returns a success message even if no browser tab has the session open (fire-and-forget UI hint).
7. Calling the tool for a non-existent session ID returns a clear error from the MCP tool (not a silent no-op).
8. The tool is covered by a unit test verifying it publishes the correct event type, session ID, path, and line.
9. The frontend event handler is covered by a unit/integration test verifying it invokes `bridge.jumpTo` and `tree.revealPath` with the correct arguments.
10. The feature is guarded by a feature flag (`ui:agent-file-open`) so it can be rolled back without a deploy.

## Constraints

- No new ConnectRPC handler needed; the existing `WatchSessions` stream carries the new event.
- The MCP tool performs no file I/O on the backend — it only publishes a UI-navigation hint.
- Path is treated as opaque UI metadata by the backend; path traversal risk is minimal (the frontend's `getFileContent` RPC already validates containment server-side before reading anything).
- Must follow the existing `ToolModule` pattern in `server/mcp/tool_modules.go`.
- Proto field numbers must not reuse reserved or existing numbers in `events.proto`.
