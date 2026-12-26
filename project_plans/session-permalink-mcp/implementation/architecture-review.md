# Architecture Review: session-permalink-mcp plan.md

**Verdict: CLEAN**

## Assessment

### Dependency rule compliance

The change stays entirely within `server/mcp` (the top-level handler layer) and `server/mcp/mcpkit` (the kernel types layer). No new imports cross the existing dependency boundaries. `mcpkit` is imported by `server/mcp` today; adding a field to `SessionSummary` in `mcpkit/types.go` does not change that direction.

### Open-Closed Principle

The change is additive: a new struct field with `omitempty`, a new parameter to two functions, one new struct field in `discoveryHandlers`. Existing behavior for callers that don't set `STAPLER_SQUAD_PUBLIC_URL` is unchanged (field absent). No existing switch statements, no type assertions, no case additions.

### Single-source-of-truth for URL construction

`sessionUIURL()` remains the single function building UI URLs. The plan correctly threads `publicURL` through to this function at the leaf level rather than duplicating URL-construction logic.

### Constructor injection pattern

The plan follows the established `publicURL string` field injection pattern used in `lifecycleHandlers` and `githubHandlers`. No deviation.

### Test seam

`discoveryHandlers.publicURL` is set at construction time from `publicURLFromEnv()`. Tests can construct `discoveryHandlers{store: ..., publicURL: "http://test"}` directly without any env var patching, which is the correct pattern (avoids `t.Setenv` process-global mutation, eligible for `t.Parallel()`).

## Concerns

### C1 — `instanceToDetail` and `instanceToSummary` signature divergence (thread-through)

Plan task 1.2.3 must add `publicURL string` to `instanceToDetail` as well and thread it to `instanceToSummary`. If instead a caller sets `SessionSummary.UIURL` after calling `instanceToDetail`, the detail's embedded summary would have an inconsistent URL. The plan's correct path is: `instanceToDetail(inst, publicURL)` → `instanceToSummary(inst, publicURL)` → `SessionSummary.UIURL`. No post-hoc patching.

**Verdict**: CONCERN (same as adversarial review C1; agree it needs disambiguation but not a BLOCKER — compile error prevents silent failure).

## Summary

Architecture is clean. The change is a textbook additive extension of an established pattern. No SOLID violations, no layer boundary crossings, no God Object growth. Disposition **Extend as-is** is confirmed correct.
