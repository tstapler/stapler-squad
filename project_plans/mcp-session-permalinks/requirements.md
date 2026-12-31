# Requirements: Expose session permalinks through the MCP API

Source: backlog item `5111098c-029d-4c11-8c03-6bc4e2710006` (non-interactive triage,
requirements transcribed from item description — no ideation interview run).

**Complexity: 1** (small wiring gap; backend logic and URL-builder already exist)

## Problem

The session-search and session-detail MCP tools (`search_sessions`, `get_session`,
`list_sessions`) return metadata such as ID, title, status, tags, branch, and paths,
but no stable link to the corresponding session in the Stapler Squad UI.  An agent
can find a session yet cannot give a user a clickable handoff link.

`create_session` and `create_session_for_pr` already return a `ui_url` field when
`STAPLER_SQUAD_PUBLIC_URL` is configured (see `server/mcp/session_ui_url.go` and
`docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md`).  The discovery
tools (`tools_discovery.go`) were never wired up with that same `publicURL` and
never populate the field on `SessionSummary`.

## Requested change

Include a `ui_url` field (matching the name already used by `create_session`) in the
responses from `list_sessions`, `get_session`, and `search_sessions`.

## Acceptance criteria

1. `list_sessions`, `get_session`, and `search_sessions` each include a `ui_url` field
   in every returned session object when `STAPLER_SQUAD_PUBLIC_URL` is set.
2. The URL format is `<base>/?session=<stableID>` — consistent with `create_session`'s
   existing `ui_url` and `sessionUIURL()` in `server/mcp/session_ui_url.go`.
3. `ui_url` is omitted (not `""`) when `STAPLER_SQUAD_PUBLIC_URL` is unset, blank,
   or not an `http(s)` URL with a hostname, matching the existing guard in `sessionUIURL()`.
4. The URL opens the session in the Stapler Squad UI, including archived/hibernated
   sessions (the web app's `shouldResolveViaGetSession` fallback handles these via
   `getSession` RPC when the session is not in the live list).
5. The MCP tool schemas document the new `ui_url` field (via the `SessionSummary`
   struct tag and the doc string in `mcpkit/types.go`).
6. Existing unit tests continue to pass; new tests cover the `ui_url` field for all
   three discovery tools when `publicURL` is set and when it is empty.

## Open Questions

None — the existing `sessionUIURL` function, `publicURLFromEnv()`, and the pattern
set by `lifecycleHandlers.publicURL` and `githubHandlers.publicURL` answer all design
questions without additional input.
