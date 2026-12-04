# Validation: Agent Open File in UI

## Adversarial Review

### Concern 1: Path traversal via MCP tool
**Risk:** An agent (or a prompt-injected agent) calls `open_file_in_ui` with `path = "../../etc/passwd"`. The backend publishes the event; the frontend's FileContentViewer requests the file via `SessionService.getFileContent`. Does the backend protect against this?

**Assessment:** The plan requires the backend to validate session ID but treats `path` as opaque UI metadata (no server-side I/O in the tool handler itself). The file *read* is initiated by the frontend via `getFileContent`, which routes through `server/services/fsops` → `fsops.ResolveContained` (path canonicalization + containment check). So the actual file content is never served to the agent, and the UI would display a "file not found outside workspace" error. This is acceptable, but the tool handler should still reject `../` prefix paths to avoid polluting the event bus with obviously bad inputs.

**Resolution:** Add `strings.Contains(filepath.Clean(path), "..")` check in the tool handler (for relative paths) to fail fast with a descriptive error. For absolute paths, accept and let the frontend handle gracefully.

### Concern 2: Event delivery to wrong session's browser
**Risk:** The `WatchSessions` stream delivers all events to all subscribers. If Alice and Bob both have sessions open, could Bob receive Alice's `ui_navigate_file` event and have his Files pane navigate unexpectedly?

**Assessment:** The existing `WatchSessions` RPC filters events by session ID on the backend before streaming — only events for the requested session ID(s) are sent to a given subscriber. Confirmed in `server/services/sessionstream/` logic. The `ui_navigate_file` event carries `session_id`; the stream filter applies. Additionally, the frontend callback in `handleSessionEvent` checks `if (sid !== sessionId) return` before invoking the navigation. Double-protected.

**Resolution:** No change needed. Document the double-guard in the `case "uiNavigateFile":` comment.

### Concern 3: Calling `open_file_in_ui` on another user's session
**Risk:** Agent in session A calls `open_file_in_ui` with `session_id` = session B's ID (a different user's session). The event bus is process-wide; it would publish the navigation event for session B.

**Assessment:** The MCP tool calls `store.FindSessionByID` for validation, which returns the session regardless of ownership. If the tool has no ownership check, session A's agent could navigate session B's UI. This is a cross-session authority escalation.

**Resolution:** Add an ownership/caller-session check. The tool's `session_id` argument should be validated against the calling session's ID (derivable from the MCP request context or the HTTP transport's session header). If `session_id != callerSessionID`, return a permission error. This follows the same gate that `diagnose_nudge_session` applies. Alternatively, enforce that the tool can only navigate the caller's own session by removing `session_id` as a parameter and always using the caller's session ID — this is simpler and eliminates the concern entirely.

**Resolution chosen:** Remove `session_id` parameter from the tool. Use the calling session's own context (passed via MCP request metadata or the existing `sessionFromContext` pattern). If the caller's session cannot be determined (stdio transport with no session context), the tool returns `ErrUnavailable`. This eliminates the cross-session risk and simplifies the API.

### Concern 4: Fire-and-forget race with tab rendering
**Risk:** Agent calls `open_file_in_ui` before the user has the session's Files tab open (or before the `useFilesV2` hook is mounted). The event arrives, `bridge.jumpTo` is called, but `pendingReveal` is set on a reducer that has no editor mounted yet. Does the reveal get lost?

**Assessment:** `useEditorBridge` stores `pendingReveal` in the reducer. The pending reveal effect fires when the editor for the target path mounts. If the tab is not open, the event switches to Files tab first, which triggers rendering. The editor mounting then clears `pendingReveal`. The existing `useFilesDeepLink` uses the same `pendingReveal` mechanism for cold-start navigation. This should work reliably.

**Resolution:** No change. Add a note in the implementation doc that the tab-switch must happen before `bridge.jumpTo` to ensure the editor mounts.

### Concern 5: LegacyFilesTab missing line scroll support
**Risk:** `files:viewer-v2` flag is off → LegacyFilesTab is rendered → `jumpTo` doesn't exist → line scroll silently skipped → user is confused.

**Assessment:** Plan already notes this. Tool still navigates the tab (selects the file), just without line scroll. User sees the right file but at the top. Acceptable degraded behavior.

**Resolution:** Document in tool description: "Line scrolling requires the files viewer v2 feature flag."

### Concern 6: `make proto-gen` regenerates TypeScript types — missing `uiNavigateFile` case handled?
**Risk:** Proto regeneration adds the new field but the TypeScript `case` switch in `useSessionService.ts` is exhaustive or uses a default that swallows the event.

**Assessment:** The existing switch has no `default` fall-through that would suppress the event. Unknown cases are simply not handled (no-op), so an event arriving before the TypeScript case is added would be silently ignored. This is benign during the rollout.

**Resolution:** Add both the Go event type and the TypeScript handler in the same PR. The feature flag prevents the event from being emitted in production until both sides are deployed.

## Pre-Implementation Checklist

- [ ] Confirm field 12 is not reserved or used in `events.proto` — VERIFIED: last used field is 11 (`remote_health_changed`)
- [ ] Confirm `coreDeps.store` exposes `FindSessionByID(ctx, id) (*instance.Instance, error)` — needs verification against `session.InstanceStore` interface
- [ ] Confirm MCP tool handler has access to calling session ID in HTTP transport context — needs verification; if not, the `session_id` removal approach (Concern 3 resolution) requires deriving session from auth header
- [ ] Confirm `defaultToolModules` modification compiles with `make build` and `tools/bazel build //server/mcp/...`
- [ ] Confirm `docs/registry/features/` JSON format matches existing files

## Sign-off Criteria

The feature is shippable when:
1. `make ci` passes (lint, test, build, Bazel `--nobuild`)
2. `make registry-generate` produces no diff after the registry JSON is added
3. Manual smoke test: agent calls `open_file_in_ui`; web UI navigates to the file and correct line within 1 second; Files tab becomes active
4. Flag-off smoke test: tool returns `ErrUnavailable`; no event published
