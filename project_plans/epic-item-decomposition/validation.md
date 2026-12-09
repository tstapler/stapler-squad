# Validation: epic-item-decomposition

**Date**: 2026-11-30

## Plan coverage check

| Requirement | Covered in plan | Notes |
|---|---|---|
| AC-1: epic item_type | Phase 1.1 schema + Phase 2.2 routing | ✓ |
| AC-2: planner decomposes into children | Phase 2.1 pipeline mode + 2.2 routing | ✓ |
| AC-3: contract/tracer_bullet first | Phase 2.1 prompt + done_command validation | ✓ |
| AC-4: topological dispatch with cap | Phase 3.1 (cap) + 3.2 (file overlap) | ✓ |
| AC-5: auto-advance on dependency done | Phase 3.3 chain-firer hook | ✓ |
| AC-6: re-plan on needs_split/discovered_from | Phase 4.1-4.2 | ✓ |
| AC-7: plan versioning | Phase 4.2 (plan_version + plan_log fields) | ✓ |
| AC-8: escalation paths | Phase 4.3 GuidanceRequest | ✓ |
| AC-9: integration child auto-wired | Phase 2.3 | ✓ |
| AC-10: UI children tab | Phase 5.1-5.2 | ✓ (read-only V1) |
| AC-11: tests | Noted throughout; explicit in implementation table | ✓ |

## Gaps and open issues

### Gap 1 — `discovered_from` child creation not in plan
The description calls for children to be able to signal `discovered_from` (new work discovered during implementation). The plan addresses `needs_split` but only mentions `discovered_from` in the Phase 4.2 event subscription without specifying how a child session sets this flag. Recommendation: add a `create_backlog_item` parameter `discovered_from_item_id` that the child session can pass, which triggers the epic re-plan via the same event path.

### Gap 2 — Budget accounting mechanism not specified
AC-8(c) requires escalation when `epic_budget_tokens` is exceeded. The plan does not specify where token usage is aggregated (per-child session telemetry is emitted but not currently summed per epic). Recommendation: add a `CountEpicChildrenTokenUsage` query in Phase 1 / add `token_budget_used int64` to `BacklogItem`, updated on each session completion.

### Gap 3 — `done_command_template` for planner validation is unspecified
Phase 2.1 notes that `done_command_template` validates required subtypes, but the actual shell command is not defined. If this is a no-op initially, the contract/tracer_bullet requirement (AC-3) is unenforced. Recommendation: define the validation command as a Go-side check called from the planner done-transition handler rather than a shell command, to avoid external process invocation.

### Gap 4 — Index on `parent_id` not in phase plan
The adversarial review (Concern 5) correctly identifies the need for a `parent_id` index. This is not listed as an explicit step in Phase 1.1. Add: `field.UUID("parent_id", uuid.UUID{}).Optional().Nillable().Comment("epic parent").Annotations(entsql.Annotation{Indexes: ...})`.

### Gap 5 — Feature flag gate not specified in code
The flag `epic_items_enabled` is mentioned in the overview but no phase step creates the flag or wires it into `claimAndSpawnCandidate`. Add an explicit Phase 1 step: register `epic_items_enabled` in `server/services/flagsvc/` with default `false`.

## Risk assessment

| Risk | Severity | Mitigation in plan |
|---|---|---|
| Re-plan + dispatch race (Concern 1) | High | Per-epic write lock in Phase 4.2 |
| `file_boundaries` inaccuracy (Concern 2) | Medium | Integration child as correctness net |
| `plan_log` growth (Concern 3) | Low | 50-entry cap + pruning |
| Planner prompt quality (Concern 4) | High | done_command validation; plan review step suggested |
| Self-referential FK perf (Concern 5) | Low | Index needed (Gap 4) |

## Verdict

The plan is **complete enough to implement** with the following pre-implementation fixes:
1. Add `discovered_from_item_id` parameter to `create_backlog_item` (Gap 1).
2. Add `token_budget_used` field + aggregation query (Gap 2).
3. Replace shell-command done validation with Go-side check (Gap 3).
4. Add `parent_id` index to Phase 1.1 (Gap 4).
5. Register `epic_items_enabled` flag in Phase 1 (Gap 5).

None of these gaps block the schema + proto work from starting. Gaps 1-3 must be resolved before Phase 4 (re-plan loop) begins.
