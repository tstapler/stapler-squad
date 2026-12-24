# Architecture Research: Session Permalinks Through MCP API

## Hotspot / prior analysis

No prior hotspot analysis found for `server/mcp/tools_discovery.go`. The file is small (~260 lines), focused, and not a known churn hotspot.

## Integration points

### Current data flow for discovery tools

```
discoveryHandlers.searchSessions / getSession / listSessions
  → instance.Instance.Snapshot()
  → instanceToSummary(inst) → mcpkit.SessionSummary
  → mcpkit.OkResult(SearchSessionsResult{Sessions: summaries})
```

### Proposed data flow

```
discoveryHandlers.searchSessions / getSession / listSessions
  → instance.Instance.Snapshot()
  → instanceToSummary(inst, d.publicURL) → mcpkit.SessionSummary{UIURL: ...}
  → mcpkit.OkResult(SearchSessionsResult{Sessions: summaries})
```

## Structural changes required

### 1. `server/mcp/mcpkit/types.go` — `SessionSummary`

Add field to `SessionSummary` (embedded by `SessionDetail`):

```go
// UIURL is the deep link to this session in the web UI; set only when
// STAPLER_SQUAD_PUBLIC_URL is configured. Format: <base>/?session=<title>.
UIURL string `json:"ui_url,omitempty"`
```

**Placement**: add after `LastActivityAt` to group metadata fields together. The `omitempty` tag matches `create_session`'s `UIURL` field policy.

**Why `SessionSummary` and not only `SessionDetail`**: `list_sessions` and `search_sessions` both return summaries, and an agent shouldn't need a follow-up `get_session` call just to get a link. Including it in the base type covers all three discovery tools.

### 2. `server/mcp/tools_discovery.go` — `discoveryHandlers` and `instanceToSummary`

```go
type discoveryHandlers struct {
    store     session.InstanceStore
    publicURL string  // add field, same pattern as lifecycleHandlers
}

func instanceToSummary(inst *instance.Instance, publicURL string) mcpkit.SessionSummary {
    snap := inst.Snapshot()
    // ... existing fields ...
    return mcpkit.SessionSummary{
        // ... existing fields ...
        UIURL: sessionUIURL(publicURL, snap.Title),
    }
}
```

`snap.Title` is the session identifier — it's what the UI uses in `/?session=<title>` routing, and it's what `SessionSummary.ID` already carries.

### 3. `server/mcp/tool_modules.go` — `newDiscoveryModule`

```go
func newDiscoveryModule(store session.InstanceStore) ToolModule {
    return toolModuleFunc(func(s *mcpserver.MCPServer) {
        registerDiscoveryTools(s, &discoveryHandlers{store: store, publicURL: publicURLFromEnv()})
    })
}
```

Mirrors exactly the pattern in `newLifecycleModule`.

### 4. `server/mcp/server.go` — tool descriptions

Update descriptions for `list_sessions`, `get_session`, and `search_sessions` to mention `ui_url`. Example for `get_session`:

> "Get full details for a single Stapler Squad session by ID. Does not include terminal output — use read_session_output for that. Includes ui_url (a direct link to the session in the web UI) when STAPLER_SQUAD_PUBLIC_URL is configured."

## Tech Debt Disposition

**Disposition: Extend as-is.** The touched area (`discoveryHandlers`, `instanceToSummary`, `SessionSummary`) is clean, focused, and follows established patterns. `discoveryHandlers` has a simple two-field struct; this change adds one field following the identical pattern used in `lifecycleHandlers` and `githubHandlers`. No SOLID violation or DDD boundary issue is present or would be introduced.

## Consistency check: session ID used for URL

`create_session` uses `createResp.Msg.Session.Id` (the proto session ID, which maps to the title/stable ID). `create_session_for_pr` uses `inst.GetStableID()` which returns `UUID` if set, otherwise `Title`.

For `instanceToSummary`, the right choice is `snap.Title`, because:
1. `SessionSummary.ID` is already set to `snap.Title` — the URL ID must match what the caller passes to other tools.
2. The UI routes by title (`/?session=<title>`), not by UUID, so using title is correct for navigation.
3. Using `inst.GetStableID()` (UUID if present) would produce a URL that the UI cannot currently resolve — the UI's session-lookup logic accepts title or UUID for `MatchesID`, but the `/?session=<id>` route parameter is typically the title.

A follow-up improvement could make `create_session_for_pr`'s `inst.GetStableID()` consistent with the discovery tools, but that is out of scope here.

## Golden test impact

`TestNewCore_should_RegisterByteIdenticalToolDefinitions` in `tool_schema_golden_test.go` SHA-256s every registered tool's input schema. Tool descriptions are part of the schema definition. Updating `list_sessions`, `get_session`, and `search_sessions` descriptions will change their hashes; the test will print the new hashes and fail until the expected values are updated. This is expected and required.

The test does NOT cover response schemas (output types), only input schemas — so adding `UIURL` to `SessionSummary` does not affect the golden hashes. Only description string changes matter.
