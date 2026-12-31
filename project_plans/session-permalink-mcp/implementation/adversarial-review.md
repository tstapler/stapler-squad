# Adversarial Review: session-permalink-mcp plan.md

**Verdict: CLEAN**

## Blockers

None.

## Concerns

### C1 — `instanceToDetail` signature threading may be missed

Task 1.2.3 notes that `instanceToDetail` calls `instanceToSummary` internally. The plan correctly identifies that `instanceToDetail` also needs a `publicURL` parameter. However, the task description says "or add `publicURL` to `instanceToDetail`'s signature" — this ambiguity could lead an implementer to choose the wrong approach. 

**Recommendation**: The plan should be explicit: `instanceToDetail` must receive `publicURL string` and thread it through to its `instanceToSummary` call. Using a closure or accessing the struct field from within a free function (which has no reference to `d`) is not possible — the function signature change is mandatory.

**Verdict**: CONCERN (not BLOCKER — it will be a compile error if handled wrong, but the plan should be explicit).

### C2 — Test coverage for `list_sessions` pagination path

The plan tests the `ui_url` field in responses but doesn't explicitly call out testing the paginated path of `list_sessions`. Since `list_sessions` builds summaries in a loop (`for i, inst := range instances`), the URL should be populated for all entries, not just the first. The test in T1.6.1 should include a multi-session case.

**Verdict**: MINOR.

## Minors

### M1 — Description append style

The plan says "append to current description" for tool descriptions. Existing descriptions don't end with periods — appended text should follow the same style (no period before the new sentence, natural English continuation). Read the current description and integrate naturally rather than blindly appending.

### M2 — `wantToolDefinitionHashes` entries for `search_sessions`

`search_sessions` is not listed separately in the tool_schema_golden_test.go excerpt shown in research. The golden test keys should be verified against the actual file — `search_sessions` may be absent because the tool was added after the last research snapshot. Confirm all three tool names appear in the hash map before submitting.

## Summary

The plan is complete and correct. The two concerns are minor — both will produce compile errors or test failures if handled incorrectly, so they cannot silently ship wrong. No structural changes to the plan are needed.
