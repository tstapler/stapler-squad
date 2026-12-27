# Stack Research: Session Permalinks Through MCP API

## Language and runtime

Go — the entire MCP server is Go. No new language or runtime dependency.

## Existing infrastructure already in place

All the primitives needed for this feature already exist in the codebase:

| Component | File | Purpose |
|---|---|---|
| `sessionUIURL(baseURL, sessionID string) string` | `server/mcp/session_ui_url.go` | Builds and validates the `?session=<id>` URL; already handles empty inputs, bad schemes, userinfo, path prefixes |
| `publicURLFromEnv() string` | `server/mcp/session_ui_url.go` | Reads `STAPLER_SQUAD_PUBLIC_URL` env var |
| `publicURL string` field pattern | `tools_lifecycle.go`, `tools_github.go` | Established pattern for carrying the base URL into a handler |
| `UIURL string \`json:"ui_url,omitempty"\`` | `tools_lifecycle.go` (`CreateSessionResult`) | Field name, type, and omitempty policy already established |

## Libraries

No new library imports needed. The feature touches only:
- `server/mcp/mcpkit/types.go` (struct field addition)
- `server/mcp/tools_discovery.go` (handler update)
- `server/mcp/tool_modules.go` (wiring update)
- `server/mcp/server.go` (tool description update)
- Test files

## Versions

No version changes required. This is purely additive within existing packages.

## Go patterns in use

- `omitempty` JSON tag — field absent when `publicURL` is empty (zero-value suppression)
- Constructor injection of `publicURL` via struct field — same pattern as `lifecycleHandlers.publicURL`
- `publicURLFromEnv()` called at construction time (not per-request) — consistent with existing lifecycle and GitHub modules
