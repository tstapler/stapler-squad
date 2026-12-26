# Requirements: Expose Session Permalinks Through the MCP API

> **Correction (implementation):** the link is `?session=<stable id>` (`GetStableID()`), not the title as written below. The UI matches the ID first, and a title link breaks on rename.

## Problem

The `search_sessions`, `get_session`, and `list_sessions` MCP tools return session metadata (ID, title, status, tags, branch, paths) but no stable link to the corresponding session in the Stapler Squad UI. An agent that finds a session cannot give a user a clickable handoff link.

The `create_session` and `create_session_for_pr` tools already return a `ui_url` field when `STAPLER_SQUAD_PUBLIC_URL` is set, using the existing `sessionUIURL()` helper in `server/mcp/session_ui_url.go`. The discovery tools lack this same capability.

## Requested Change

Include a stable UI `url` or `permalink` in the responses from `search_sessions`, `get_session`, and `list_sessions`.

## Acceptance Criteria

1. **AC1 — Field present in all discovery tools**: Every session returned by `list_sessions`, `get_session`, and `search_sessions` includes a `ui_url` field (string) when `STAPLER_SQUAD_PUBLIC_URL` is configured.

2. **AC2 — Field absent when no public URL is configured**: The `ui_url` field is omitted (not an empty string) from responses when `STAPLER_SQUAD_PUBLIC_URL` is unset or blank, consistent with how `create_session` handles it.

3. **AC3 — URL opens the session in the Stapler Squad UI**: The URL follows the pattern `<base>/?session=<title>`, matching the format produced by the existing `sessionUIURL()` helper, and navigates directly to the session (including archived/hibernated sessions).

4. **AC4 — Works for archived/hibernated sessions**: Archived and hibernated sessions appear in search/list/get results (they already do) and get a `ui_url` like any active session — the URL is stable across session states.

5. **AC5 — MCP tool schemas document the new field**: Tool descriptions for `list_sessions`, `get_session`, and `search_sessions` are updated to mention the `ui_url` field and its conditionality.

6. **AC6 — Naming consistency with `create_session`**: The field is named `ui_url` in JSON output, matching the existing `create_session` response field exactly.

7. **AC7 — Golden test updated**: `TestNewCore_should_RegisterByteIdenticalToolDefinitions` (tool_schema_golden_test.go) passes after tool description updates. The discovery unit tests cover the `ui_url` population and omission cases.

## Out of Scope

- Changing the URL scheme (it already works for all statuses via the `/?session=<id>` deep link).
- Modifying `create_session` or `create_session_for_pr` (they already return `ui_url`).
- Making `STAPLER_SQUAD_PUBLIC_URL` required or adding new configuration options.
- Changes to the proto/ConnectRPC layer (this is MCP-only).
