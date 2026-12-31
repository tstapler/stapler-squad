# Pre-Mortem: session-permalink-mcp

## Scenario: "It shipped, but agents still don't get a UI link"

### P1 — `STAPLER_SQUAD_PUBLIC_URL` not configured in deployment

**Failure mode**: The env var is not set in the user's MCP server config (Claude Desktop config, shell profile, or systemd unit), so `publicURLFromEnv()` returns `""`, and `ui_url` is absent from every response. Agents see no link even though the feature is deployed.

**Prevention**: The tool description update (AC5) must clearly state the conditionality on `STAPLER_SQUAD_PUBLIC_URL`. Documentation (`docs/how-to/dispatch-sessions-over-mcp-and-return-ui-links.md`) already references this env var — verify it covers the discovery tools after this feature lands.

**Residual risk**: Low. Users who already use `create_session` and see `ui_url` there will understand the same variable applies. New users need the docs.

### P2 — Golden test hash updated for wrong set of tools

**Failure mode**: Implementer updates description for `get_session` and `list_sessions` but forgets `search_sessions` (or vice versa). CI fails on the golden test with one hash wrong. Easy to catch but wastes a CI cycle.

**Prevention**: Task 1.5.1 specifies all three tool names explicitly. Run the full test locally before pushing.

### P3 — `instanceToDetail` not updated — `get_session` returns no URL

**Failure mode**: Implementer updates `instanceToSummary` signature but forgets to update `instanceToDetail` (which calls `instanceToSummary`). `list_sessions` and `search_sessions` work, but `get_session` returns no URL.

**Prevention**: This will be a compile error (mismatched argument count) if `instanceToSummary`'s signature is correctly updated. The plan makes this explicit in Task 1.2.3. UT-5 specifically tests `get_session`.

**Residual risk**: Zero post-compile.

---

## Summary

| Priority | Risk | Likelihood | Mitigation |
|---|---|---|---|
| P1 | Env var not set at deployment | Medium | Tool description + existing docs |
| P2 | Wrong golden test hash set | Low | Run test locally before push |
| P3 | `instanceToDetail` not updated | Very low | Compile error catches it; UT-5 catches runtime |

No P1 items require plan changes — all mitigations are documentation/process, not code design changes.
