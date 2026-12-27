# Implementation Plan: mcp-session-permalinks

**Complexity:** 1 — small wiring gap; all backend logic already exists.  
**Effort estimate:** ~2h

---

## Context

`create_session` and `create_session_for_pr` already return `ui_url` via
`sessionUIURL(publicURL, sessionID)` in `server/mcp/session_ui_url.go`.  The discovery
handlers (`list_sessions`, `get_session`, `search_sessions`) were never wired with a
`publicURL`, so their `SessionSummary` results omit the field.  This plan closes that gap
using the identical pattern already in `lifecycleHandlers` and `githubHandlers`.

---

## Tech Debt Disposition

N/A — complexity 1.  Touched area (`server/mcp/tools_discovery.go`) is stable and well-covered
by existing tests.  Disposition: **Extend as-is** (the change follows an established pattern
without deepening any structural debt).

---

## Epic 1: Expose `ui_url` in session discovery tools

### Story 1.1 — Add `UIURL` to `SessionSummary`

**File:** `server/mcp/mcpkit/types.go`

Add field after `LastActivityAt`:

```go
// UIURL is a stable deep link to this session in the Stapler Squad web UI.
// Set only when STAPLER_SQUAD_PUBLIC_URL is configured; omitted otherwise.
// Format: <base>/?session=<stableID>  (consistent with create_session's ui_url).
UIURL string `json:"ui_url,omitempty"`
```

**AC:** `SessionSummary` JSON includes `"ui_url"` when non-empty; field absent when empty
(omitempty).

---

### Story 1.2 — Accept `publicURL` in `instanceToSummary` / `instanceToDetail`

**File:** `server/mcp/tools_discovery.go`

1. Add `publicURL string` field to `discoveryHandlers`:
   ```go
   type discoveryHandlers struct {
       store     session.InstanceStore
       publicURL string
   }
   ```

2. Change `instanceToSummary` signature to accept `publicURL`:
   ```go
   func instanceToSummary(inst *instance.Instance, publicURL string) mcpkit.SessionSummary {
   ```
   Populate the new field:
   ```go
   UIURL: sessionUIURL(publicURL, inst.GetStableID()),
   ```

3. `instanceToDetail` calls `instanceToSummary` — update it:
   ```go
   func instanceToDetail(inst *instance.Instance, publicURL string) mcpkit.SessionDetail {
       snap := inst.Snapshot()
       return mcpkit.SessionDetail{
           SessionSummary: instanceToSummary(inst, publicURL),
           ...
       }
   }
   ```

4. Update the three handler call sites inside `discoveryHandlers` to pass `d.publicURL`:
   - `listSessions`: `summaries[i] = instanceToSummary(inst, d.publicURL)`
   - `getSession`: `detail := instanceToDetail(inst, d.publicURL)`
   - `searchSessions`: `summaries[i] = instanceToSummary(inst, d.publicURL)`

**AC:** `instanceToSummary` / `instanceToDetail` are pure functions; no global state read.

---

### Story 1.3 — Wire `publicURL` into `newDiscoveryModule`

**File:** `server/mcp/tool_modules.go`

Change line 93:
```go
// Before:
func newDiscoveryModule(store session.InstanceStore) ToolModule {
    return toolModuleFunc(func(s *mcpserver.MCPServer) { registerDiscoveryTools(s, &discoveryHandlers{store: store}) })
}

// After:
func newDiscoveryModule(store session.InstanceStore, publicURL string) ToolModule {
    return toolModuleFunc(func(s *mcpserver.MCPServer) { registerDiscoveryTools(s, &discoveryHandlers{store: store, publicURL: publicURL}) })
}
```

Update the call in `defaultToolModules` (line 68):
```go
newDiscoveryModule(d.store, publicURLFromEnv()),
```

**AC:** `STAPLER_SQUAD_PUBLIC_URL=https://ssq.example.com go run .` → discovery tools return
`"ui_url": "https://ssq.example.com/?session=<id>"`.

---

### Story 1.4 — Fix callers of `instanceToSummary` / `instanceToDetail` in other tool files

Both `tools_github.go` and `tools_lifecycle.go` call these functions.  The signature
change is a compile-time error; both handlers already have a `publicURL` field.

**File:** `server/mcp/tools_github.go`

- Line 193: `detail := instanceToDetail(inst, gh.publicURL)`
- Line 293: `detail := instanceToDetail(inst, gh.publicURL)`

**File:** `server/mcp/tools_lifecycle.go`

- Line 286: `detail := instanceToDetail(inst, lh.publicURL)`
- Line 470: `detail := instanceToDetail(inst, lh.publicURL)`
- Line 504: `detail := instanceToDetail(inst, lh.publicURL)`
- Line 655: `detail := instanceToDetail(inst, lh.publicURL)`

Note: `tools_lifecycle.go` builds `uiURL := sessionUIURL(lh.publicURL, sessionID)` separately
for the top-level `CreateSessionResult.UIURL` field (line 233).  After this change,
`result.Session.UIURL` will also be populated via `instanceToDetail`.  This is acceptable
(redundant but consistent); do not remove the top-level field — it is part of the
`CreateSessionResult` contract and exists before the Session is known in the StillCreating path.

**AC:** `go build ./server/mcp/...` passes with zero errors.

---

### Story 1.5 — Tests

**File:** `server/mcp/tools_discovery_test.go`

Add two test functions:

1. `TestSessionSummaryUIURL_set` — creates a `discoveryHandlers` with `publicURL:
   "https://ssq.example.com"`, calls `listSessions` / `getSession` / `searchSessions`, and
   asserts `result.Sessions[0].UIURL` equals `"https://ssq.example.com/?session=<stableID>"`.

2. `TestSessionSummaryUIURL_empty` — creates a `discoveryHandlers` with empty `publicURL`,
   asserts `UIURL == ""` for all three tools.

Update `TestSessionSummaryFields` to assert the new `UIURL` field when `publicURL` is set.

**AC:** `go test ./server/mcp/... -run TestSessionSummaryUI` passes.

---

### Story 1.6 — Doc update

**File:** `docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md`

Replace the last bullet in the "Behavior and limits" section:

> `create_session` and `create_session_for_pr` return the link, including when the session
> is still being created (`still_creating`).

With:

> `create_session`, `create_session_for_pr`, `list_sessions`, `get_session`, and
> `search_sessions` all return `ui_url` on each session object when the variable is set.
> For `create_session` / `create_session_for_pr` the link is also mirrored at the top-level
> `ui_url` field of the result (available even on the `still_creating` path where only the
> session ID is known, not a fully resolved instance).

**AC:** Doc reflects the full set of tools that emit `ui_url`.

---

## Migration Plan

N/A — complexity 1.

## Observability Plan

N/A — complexity 1.

## Risk Control

N/A — complexity 1.

---

## Unresolved Questions

None.
