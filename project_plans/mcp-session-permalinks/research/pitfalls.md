# Pitfalls Research: mcp-session-permalinks

## 1. URL ID mismatch with what the web app resolves

`SessionSummary.ID` is set to `snap.Title`, but the web app's deep-link path resolves
`?session=<id>` by checking the live list first (by title), then falling back to
`getSession` RPC.  `create_session` uses `createResp.Msg.Session.Id` (the proto ID,
typically the UUID) for its `ui_url`.  The GitHub tools use `inst.GetStableID()`
(UUID if present, else title).

**Risk:** using `snap.Title` for the URL works for new sessions (UUID present →
`GetStableID` returns UUID → URL carries UUID → web app resolves it) but only
because `instanceToSummary` already has the full instance, not just the snapshot.

**Mitigation:** call `inst.GetStableID()` for the URL ID, consistent with
`tools_github.go:197` (`sessionUIURL(gh.publicURL, inst.GetStableID())`).

## 2. Breaking callers of `instanceToSummary`

Adding a `publicURL` parameter changes the signature of a package-level function.
Callers in `tools_github.go` and `tools_lifecycle.go` must be updated in the same PR.
A missed caller produces a compile error (not a silent bug), so the risk is low.

**Mitigation:** `go build ./server/mcp/...` catches every missed call site.

## 3. Golden test drift

`tool_schema_golden_test.go` and `tool_set_golden_test.go` golden files encode the MCP
tool schema JSON.  Adding a struct field to `SessionSummary` does **not** change the
MCP tool's input schema (only output), so these golden files are unaffected.  However,
`tools_discovery_test.go`'s `TestSessionSummaryFields` test asserts specific field
values and will need a new assertion for `ui_url`.

**Mitigation:** update `TestSessionSummaryFields` and add a parallel table-test case
for the empty-publicURL path.

## 4. Credential leak via URL

`sessionUIURL()` already rejects URLs with userinfo (`admin:s3cret@host`).  The URL
is built from the operator-controlled `STAPLER_SQUAD_PUBLIC_URL`, not from
user-supplied input.  No new leak surface created.

## 5. Variable read-at-startup vs. hot-reload

`publicURLFromEnv()` is called once in `newDiscoveryModule` at server startup (same as
`newLifecycleModule`).  A change to the env var requires a restart.  This is the
existing documented behavior and is not a regression.

## Summary

- Use `inst.GetStableID()` (not `snap.Title`) to match GitHub tools and avoid UUID/title inconsistency.
- Compile-time safety: changing `instanceToSummary`'s signature surfaces all call sites.
- No golden test breakage; targeted unit-test update needed.
