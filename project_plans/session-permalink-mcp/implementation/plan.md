# Implementation Plan: Session Permalinks Through MCP API

> **Correction (implementation):** the link is `?session=<stable id>` (`GetStableID()`), not the title as written below. The UI matches the ID first, and a title link breaks on rename.

**Project**: session-permalink-mcp  
**Complexity**: 2 (additive feature, existing pattern, 4 files touched)  
**Estimated diff**: ~60 lines changed + ~40 lines of new tests

---

## Domain Glossary

| Term | Definition |
|---|---|
| `ui_url` | The JSON field name for the web UI deep link to a session, as used in `create_session` and `create_session_for_pr` responses |
| `publicURL` | The base URL of the Stapler Squad web UI, read from `STAPLER_SQUAD_PUBLIC_URL` at process start |
| `SessionSummary` | The base DTO type returned by all three discovery tools; extends to `SessionDetail` for `get_session` |
| `discoveryHandlers` | The Go struct handling `list_sessions`, `get_session`, `search_sessions` in `server/mcp/tools_discovery.go` |
| `sessionUIURL` | The existing helper in `session_ui_url.go` that builds and validates the `?session=<id>` URL |

---

## Tech Debt Disposition

**None identified.** `discoveryHandlers` is a clean, focused struct. The change follows an already-established pattern used in `lifecycleHandlers` and `githubHandlers`. Disposition: **Extend as-is**.

---

## Migration Plan

N/A — additive JSON field with `omitempty`. Existing consumers see field absent (zero value) with no behavioral change. No database migration, no proto change.

---

## Observability Plan

N/A — this feature adds a URL to existing response payloads. No new metrics, logs, or traces needed. The URL generation path (`sessionUIURL`) is a pure function.

---

## Risk Controls

| Risk | Control |
|---|---|
| Golden test hash mismatch breaks CI | Run test locally first to get new hash; include hash update in same commit |
| Wrong session ID in URL (UUID vs title) | Use `snap.Title` explicitly (matches `SessionSummary.ID` already) |
| Field added to `SessionSummary` without `omitempty` leaks empty strings | Enforce `omitempty` tag; add test asserting field absent when no publicURL |

---

## Epic 1: Add `ui_url` to MCP discovery tool responses

### Story 1.1: Add `UIURL` field to `SessionSummary`

**Acceptance criteria**: `SessionSummary` has `UIURL string \`json:"ui_url,omitempty"\`` added after `LastActivityAt`. The field appears in JSON output when non-empty and is absent (not `""`) when empty.

**Files**: `server/mcp/mcpkit/types.go`

#### Task 1.1.1 — Add `UIURL` field to `SessionSummary`

Add after the `LastActivityAt` field in `SessionSummary`:

```go
// UIURL is the deep link to this session in the web UI; set only when
// STAPLER_SQUAD_PUBLIC_URL is configured. Format: <base>/?session=<title>.
UIURL string `json:"ui_url,omitempty"`
```

**Estimate**: 5 min  
**Category**: backend

---

### Story 1.2: Wire `publicURL` into `discoveryHandlers` and `instanceToSummary`

**Acceptance criteria**: `discoveryHandlers` holds `publicURL string`. `instanceToSummary` accepts `publicURL string` and populates `UIURL` using `sessionUIURL(publicURL, snap.Title)`. All three call sites (`listSessions`, `searchSessions`, `getSession`) pass `d.publicURL`.

**Files**: `server/mcp/tools_discovery.go`

#### Task 1.2.1 — Add `publicURL` field to `discoveryHandlers`

```go
type discoveryHandlers struct {
    store     session.InstanceStore
    publicURL string
}
```

**Estimate**: 5 min  
**Category**: backend

#### Task 1.2.2 — Update `instanceToSummary` signature and body

Change:
```go
func instanceToSummary(inst *instance.Instance) mcpkit.SessionSummary {
```
to:
```go
func instanceToSummary(inst *instance.Instance, publicURL string) mcpkit.SessionSummary {
```

Add `UIURL: sessionUIURL(publicURL, snap.Title)` to the returned struct literal, after `LastActivityAt`.

**Estimate**: 10 min  
**Category**: backend

#### Task 1.2.3 — Update the three call sites of `instanceToSummary`

In `listSessions`, `searchSessions`, and `getSession`, change each `instanceToSummary(inst)` to `instanceToSummary(inst, d.publicURL)`.

There are exactly three occurrences:
- `listSessions`: line ~139 `summaries[i] = instanceToSummary(inst)`
- `searchSessions`: line ~225 `summaries[i] = instanceToSummary(inst)`
- `getSession`: line ~165 `detail := instanceToDetail(inst)` — `instanceToDetail` calls `instanceToSummary`, so update `instanceToDetail` to pass `publicURL` through, or add `publicURL` to `instanceToDetail`'s signature and thread it through.

Note: `instanceToDetail` calls `instanceToSummary` internally. The correct approach is to add `publicURL string` to `instanceToDetail` as well, and update its single call site in `getSession`. This keeps `instanceToDetail` consistent.

**Estimate**: 10 min  
**Category**: backend

---

### Story 1.3: Update `newDiscoveryModule` wiring

**Acceptance criteria**: `newDiscoveryModule` constructs `discoveryHandlers` with `publicURL: publicURLFromEnv()`, matching the pattern used in `newLifecycleModule`.

**Files**: `server/mcp/tool_modules.go`

#### Task 1.3.1 — Update `newDiscoveryModule`

Change:
```go
func newDiscoveryModule(store session.InstanceStore) ToolModule {
    return toolModuleFunc(func(s *mcpserver.MCPServer) {
        registerDiscoveryTools(s, &discoveryHandlers{store: store})
    })
}
```
to:
```go
func newDiscoveryModule(store session.InstanceStore) ToolModule {
    return toolModuleFunc(func(s *mcpserver.MCPServer) {
        registerDiscoveryTools(s, &discoveryHandlers{store: store, publicURL: publicURLFromEnv()})
    })
}
```

**Estimate**: 5 min  
**Category**: backend

---

### Story 1.4: Update tool descriptions to document `ui_url`

**Acceptance criteria**: The `mcpgo.WithDescription(...)` calls for `list_sessions`, `get_session`, and `search_sessions` in `registerDiscoveryTools` mention `ui_url` and its conditionality on `STAPLER_SQUAD_PUBLIC_URL`.

**Files**: `server/mcp/server.go`

#### Task 1.4.1 — Update `list_sessions` description

Append to current description:
> " Includes ui_url (a direct link to each session in the web UI) when STAPLER_SQUAD_PUBLIC_URL is configured."

**Estimate**: 5 min  
**Category**: backend

#### Task 1.4.2 — Update `get_session` description

Append to current description:
> " Includes ui_url (a direct link to the session in the web UI) when STAPLER_SQUAD_PUBLIC_URL is configured."

**Estimate**: 5 min  
**Category**: backend

#### Task 1.4.3 — Update `search_sessions` description

Append to current description:
> " Includes ui_url (a direct link to each matching session in the web UI) when STAPLER_SQUAD_PUBLIC_URL is configured."

**Estimate**: 5 min  
**Category**: backend

---

### Story 1.5: Update golden test hashes

**Acceptance criteria**: `TestNewCore_should_RegisterByteIdenticalToolDefinitions` passes. The three hashes for `get_session`, `list_sessions`, and `search_sessions` in `wantToolDefinitionHashes` are updated to reflect the new tool descriptions.

**Files**: `server/mcp/tool_schema_golden_test.go`

#### Task 1.5.1 — Run test, capture new hashes, update `wantToolDefinitionHashes`

Run `go test ./server/mcp/... -run TestNewCore_should_RegisterByteIdenticalToolDefinitions -v` to get the failure output showing the new hash values. Update the three entries in `wantToolDefinitionHashes`:
- `"get_session"`: update hash
- `"list_sessions"`: update hash
- `"search_sessions"`: update hash

**Estimate**: 10 min  
**Category**: test

---

### Story 1.6: Add unit tests for `ui_url` in discovery tool responses

**Acceptance criteria**: New tests verify: (a) `ui_url` present and correctly formed when `publicURL` is set; (b) `ui_url` absent from JSON when `publicURL` is empty; (c) all three tools (`list_sessions`, `get_session`, `search_sessions`) are covered.

**Files**: `server/mcp/tools_discovery_test.go`

#### Task 1.6.1 — Add `publicURL` to `discoveryHandlers` test construction

Existing test helpers that construct `discoveryHandlers` directly (e.g. for `matchesSearch` tests) pass no `publicURL` and are unaffected (zero value → no URL). Tests for the response shape need to construct `discoveryHandlers{store: ..., publicURL: "http://localhost:8543"}` and assert the returned `SessionSummary.UIURL` value.

Add a table-driven test `TestDiscovery_UIURLField` covering:
1. `publicURL` set → `ui_url` is `"http://localhost:8543/?session=<title>"` in all three tools
2. `publicURL` empty → `ui_url` field absent from marshaled JSON in all three tools

**Estimate**: 30 min  
**Category**: test

---

## Unresolved Questions

None — all open questions were resolved during research.

---

## Flagged Choices

None. The design follows an established pattern exactly. No ADRs required.

---

## Implementation Order

1. T1.1.1 (struct field) → T1.2.1–T1.2.3 (handler wiring) → T1.3.1 (module wiring) → T1.4.1–T1.4.3 (descriptions) → T1.5.1 (golden test) → T1.6.1 (unit tests)

Tasks 1.1.1 through 1.4.3 must be done before the golden test update (1.5.1) since the hash depends on the final description text. All test tasks (1.5.1, 1.6.1) can be done in parallel after the production code is complete.
