# Stack Research: mcp-session-permalinks

## Language and framework

Go 1.23+ (see `go.mod`). MCP server package: `github.com/mark3labs/mcp-go` (already
present). No new dependencies required.

## Key existing pieces

| File | Role |
|---|---|
| `server/mcp/session_ui_url.go` | `sessionUIURL(baseURL, sessionID string) string` builds `?session=<id>` deep links; `publicURLFromEnv()` reads `STAPLER_SQUAD_PUBLIC_URL`. |
| `server/mcp/mcpkit/types.go` | `SessionSummary` and `SessionDetail` structs that all discovery/lifecycle/github tools return. |
| `server/mcp/tools_discovery.go` | `instanceToSummary` and `instanceToDetail` helpers; `discoveryHandlers` struct. |
| `server/mcp/tool_modules.go` | `newDiscoveryModule` wires `discoveryHandlers`; `newLifecycleModule` and `newGitHubModule` already pass `publicURLFromEnv()` to their handler structs. |

## Patterns in use

- `lifecycleHandlers.publicURL` (line 46, `tools_lifecycle.go`) and
  `githubHandlers.publicURL` (line 35, `tools_github.go`) carry the env-var value.
- `inst.GetStableID()` (`session/instance/internal/record/state.go:233`) returns UUID
  if set, else Title — the same ID format the GitHub tools use for `sessionUIURL`.
- JSON field name convention: `json:"ui_url,omitempty"` — matches `create_session`'s
  existing `UIURL` field.

## Summary

- All needed library code exists: no new imports or dependencies.
- Pattern to follow: copy `publicURL string` field from `lifecycleHandlers` / `githubHandlers` into `discoveryHandlers`.
- Use `inst.GetStableID()` for the session ID in the URL (UUID when present, title as fallback).
