# Pitfalls Research: Session Permalinks Through MCP API

## P1 — Golden test hash mismatch (most likely CI failure)

`TestNewCore_should_RegisterByteIdenticalToolDefinitions` pins every tool's wire description by SHA-256. Any change to `list_sessions`, `get_session`, or `search_sessions` descriptions will break this test. This is **expected behavior** (the test exists to catch accidental description drift), but the implementer must:
1. Run the test to get the new hashes printed in the failure message.
2. Update the expected hash map in the test file.

Failing to do this is the #1 risk for a CI failure on this PR.

## P2 — Session ID used in URL must match UI routing

`sessionUIURL(publicURL, snap.Title)` is the correct call. Using `inst.UUID` or `inst.GetStableID()` would produce a URL with the UUID, which the UI's `/?session=<id>` route may not resolve correctly (the route parameter is typically the title, not the UUID). `create_session_for_pr` currently uses `inst.GetStableID()` — if UUID is set, that URL would use UUID. This inconsistency is pre-existing and out of scope, but the new code should use `snap.Title` to match what `SessionSummary.ID` already carries.

## P3 — `instanceToSummary` signature change affects all callers

`instanceToSummary` is currently called in three places within `tools_discovery.go`. Adding a `publicURL string` parameter requires updating all three call sites. `listSessions`, `searchSessions`, and `getSession` each call it; all three will need the `d.publicURL` argument. Missing any one of these would compile (the function wouldn't be called with the wrong arity — it would be a compile error), so the risk is minimal.

## P4 — `SessionSummary` is a shared type used by external consumers

`mcpkit.SessionSummary` is the type returned to MCP callers. Adding a new `omitempty` JSON field is backward-compatible: existing consumers see an empty/absent field and are unaffected. There is no risk of breaking external consumers.

## P5 — `publicURLFromEnv()` called at construction time (startup), not per-request

This is the existing pattern for `lifecycleHandlers` and `githubHandlers`. It means: if `STAPLER_SQUAD_PUBLIC_URL` changes after the server starts, the handlers keep the original value until restart. This is acceptable and consistent with existing behavior — the env var is a deployment-time configuration, not a runtime setting.

## P6 — Tool description update must be reflected in `TestNewCore_should_RegisterByteIdenticalToolDefinitions` AND `tool_set_golden_test.go`

There are two golden test files. `tool_schema_golden_test.go` checks hashes. `tool_set_golden_test.go` checks the set of registered tool names. Only tool name registration changes affect the second test; description-only changes affect only the first. No new tools are being registered, so only the hash test needs updating.

## P7 — `mcpkit/types_test.go` may have serialization tests for `SessionSummary`

The `mcpkit/types_test.go` file may snapshot the JSON serialization of `SessionSummary`. If it does, adding `UIURL` with `omitempty` would not break existing test cases (the field is absent when empty), but any test that marshals a `SessionSummary` with a non-empty `UIURL` would need a new test case. Check the file before submitting.
