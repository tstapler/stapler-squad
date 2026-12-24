# Validation Plan: Session Permalinks Through MCP API

## Unit Tests

### UT-1: `ui_url` present in `SessionSummary` when `publicURL` configured

**Covers**: AC1, AC3, AC6  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: construct `discoveryHandlers{store: stubStore, publicURL: "http://localhost:8543"}` with one seeded session titled `"my-session"`. Call `searchSessions`, `listSessions`, and `getSession`. Assert each returned session has `UIURL == "http://localhost:8543/?session=my-session"`.

### UT-2: `ui_url` absent from JSON when `publicURL` empty

**Covers**: AC2, AC6  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Construct `discoveryHandlers{store: stubStore, publicURL: ""}` (or no `publicURL` field set). Call each of the three discovery tools. Marshal the result to JSON. Assert the JSON string does NOT contain `"ui_url"` key — the field must be absent, not `""`.

### UT-3: URL-safe encoding of session title with special characters

**Covers**: AC3  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Seed a session with title `"fix bug/1 auth"`. Call `searchSessions` with `publicURL: "http://localhost:8543"`. Assert `UIURL == "http://localhost:8543/?session=fix+bug%2F1+auth"` (matches `sessionUIURL` encoding behavior already tested in `session_ui_url_test.go`).

### UT-4: `ui_url` present for archived/hibernated sessions

**Covers**: AC4  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Seed a session with status `Archived` or `Hibernated`. Call `listSessions` with no status filter. Assert the archived session appears in results with a valid `UIURL`. (Archived sessions already appear in list results; this confirms URL generation doesn't gate on status.)

### UT-5: `ui_url` in `SessionDetail` matches the embedded `SessionSummary.UIURL`

**Covers**: AC1, AC3  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Call `getSession` with `publicURL` set. Assert `result.Session.UIURL == "http://localhost:8543/?session=<title>"` — verifying that `SessionDetail` (which embeds `SessionSummary`) correctly inherits the URL through `instanceToDetail` → `instanceToSummary`.

### UT-6: `ui_url` present on all sessions in a paginated `list_sessions` response

**Covers**: AC1  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Seed 3 sessions with distinct titles. Call `listSessions` with `limit=2`. Assert both sessions in the first page have correct non-empty `UIURL`. Fetch the second page via cursor and assert the remaining session also has `UIURL`.

### UT-7: Invalid `STAPLER_SQUAD_PUBLIC_URL` value produces absent `ui_url`

**Covers**: AC2  
**File**: `server/mcp/tools_discovery_test.go`  
**Mechanism**: Construct `discoveryHandlers{store: ..., publicURL: "javascript:alert(1)"}`. Call `searchSessions`. Assert `UIURL` is `""` (and absent from marshaled JSON), because `sessionUIURL` rejects non-http(s) schemes.

---

## Integration Tests

### IT-1: `newDiscoveryModule` wires `publicURLFromEnv()` correctly

**Covers**: AC1 (wiring path)  
**File**: `server/mcp/tool_modules_test.go` or existing `server_integration_test.go`  
**Mechanism**: Set `STAPLER_SQUAD_PUBLIC_URL=http://localhost:8543` via `t.Setenv`. Build a `NewCore(...)` and retrieve the `list_sessions` tool. Call it with a seeded store. Assert the response includes `ui_url`.

**Note**: Since `publicURLFromEnv()` is called at construction time (in `newDiscoveryModule`), this test must set the env var before calling `NewCore`.

### IT-2: Golden test passes after description update

**Covers**: AC5, AC7  
**File**: `server/mcp/tool_schema_golden_test.go`  
**Mechanism**: `TestNewCore_should_RegisterByteIdenticalToolDefinitions` — this test already exists. After updating the three tool descriptions and updating the hash values in `wantToolDefinitionHashes`, the test must pass. CI will catch any mismatch.

---

## Acceptance Criteria Traceability

| AC | Test(s) covering it |
|---|---|
| AC1 — `ui_url` present when `STAPLER_SQUAD_PUBLIC_URL` configured | UT-1, UT-4, UT-5, UT-6, IT-1 |
| AC2 — `ui_url` absent when no public URL | UT-2, UT-7 |
| AC3 — URL opens the session in the UI (`?session=<title>`) | UT-1, UT-3, UT-5 |
| AC4 — Works for archived/hibernated sessions | UT-4 |
| AC5 — Tool schemas document the `ui_url` field | IT-2 (description hash), manual review of description strings |
| AC6 — Field named `ui_url` in JSON output | UT-1 (JSON marshal check), UT-2 (absence check) |
| AC7 — Golden test updated and passing | IT-2 |

**Coverage**: 7/7 ACs covered.

---

## Out-of-scope (not tested here)

- `sessionUIURL` function correctness — already covered by `TestSessionUIURL` in `session_ui_url_test.go` (10 cases including edge cases).
- `create_session` / `create_session_for_pr` `ui_url` behavior — pre-existing, not modified.
