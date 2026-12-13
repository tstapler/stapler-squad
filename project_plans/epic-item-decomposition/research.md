# Research: epic-item-decomposition

**Date**: 2026-11-30

## Key Building Blocks

### Reusable infrastructure

**Dependency dispatch** (`server/services/backlogsvc/backlog_service_triage.go:793`):
`DequeueNextQueuedItems` already batches `UnresolvedBlockerItemIDs` in one query and passes `hasUnresolvedBlockers` into `claimAndSpawnCandidate`. The file-overlap check and per-epic concurrency cap are new filters to inject at lines 845–863 (after the existing `dequeueSpawnBlocks` gate).

**Dependency store** (`session/backlogstore/dependency_queries.go`, `dependency_writers.go`):
`AddBacklogItemDependency` / `RemoveBacklogItemDependency` / `UnresolvedBlockerItemIDs` are production-ready. Cycle detection already exists (rejected with `invalid_argument` on add). No changes needed to the dependency store itself.

**File-overlap attribution** (`session/backlogstore/integration_attribution.go:29`):
`AttributeByFileOverlap` already scores attribution confidence. The same logic can guard concurrent dispatch: two children with overlapping `file_boundaries` sets skip concurrent dispatch.

**Rework cap** (`session/ent/schema/backlog_item.go:142`):
`rework_cap_override` is an existing per-item field. `rework_cap` is a named `StuckReason` handled in `session/backlog/reviewgate/gate.go:665`. The re-plan trigger (`rework_count >= 2`) can subscribe to the same `notifyReworkCapHit` hook that currently escalates to the operator — redirect it to a re-plan call when `parent_id` is set.

**Integration child** (`session/ent/schema/backlog_item.go:164-173`):
`is_integration_child`, `integration_child_id`, `integration_fix_count`, and `CreateEpicIntegrationChild` RPC already exist. Auto-calling this after the planner completes is a small addition to the planning done-transition handler.

**Pipeline mode seed** (`session/pipelinemode/pipeline_mode_seed.go`):
The seeding pattern (`EnsureDefaultSDDPipelineMode`) is well-established. A new `EnsureEpicPlannerPipelineMode` following the identical create-if-missing discipline is the right model for the `epic_planner` pipeline mode.

**Chain firer** (`session/backlog/chains/firer.go`):
Constants `maxChainDepth=5`, `maxInFlightChainFires=20`, `maxChainWaitDuration=1h` show the runaway-prevention model. The per-epic concurrency cap (~3-5 children) mirrors this discipline.

### Schema changes needed

New fields on `session/ent/schema/backlog_item.go`:
- `item_type string` — `"task"` (default) or `"epic"`
- `item_subtype string` — `""`, `"contract"`, `"tracer_bullet"`, `"slice"`, `"integration"`
- `parent_id uuid` (optional, FK to same table) — child → epic link
- `plan_version int` default 1 — increments on each re-plan
- `plan_log string` (optional, JSON array) — append-only `{version, reason, changed_children, timestamp}` entries
- `needs_split bool` default false — set when rework_count ≥ 2 on a child
- `epic_concurrency_cap int` (optional, default 3) — per-epic slot limit
- `epic_budget_tokens int64` (optional) — total token ceiling across all children

No new junction tables needed; `parent_id` FK and existing `BacklogItemDependency` table cover the structure.

### Planner pipeline stage

The `epic_planner` pipeline mode uses `triage_prompt_template` to hold the decomposition prompt. The planner session calls the `create_backlog_item` MCP tool for each child, then `create_epic_integration_child` once all siblings exist. The pipeline mode's `done_command_template` can validate that all required subtypes (contract, tracer_bullet) were created before marking planning done.

## Risk Areas

**Schema migration size**: 7–8 new columns on the already-wide `backlog_item` table. The SQLite migrations are additive (ALTER TABLE ADD COLUMN), low risk individually. `plan_log` as JSON text avoids a new junction table but limits queryability.

**Concurrency of re-plan vs dispatch**: A re-plan increments `plan_version` and may add/remove child items while `DequeueNextQueuedItems` is scanning children. The existing `dequeueMu` lock in `BacklogService` does not cover the re-plan goroutine. Needs an explicit per-epic re-plan serialization lock (or a re-plan-request queue with a single worker per epic).

**File-overlap check accuracy**: `file_boundaries` is set by the planner from decomposition, not from actual diff output. If the planner over-annotates (every child claims the whole repo), the file-overlap gate blocks all concurrent dispatch. The planner prompt must be explicit about tight, non-overlapping file sets.

**Topological sort correctness with cycles**: `AddBacklogItemDependency` already rejects intra-planner cycles at write time. However, a child session calling `create_backlog_item` with `depends_on` targeting a not-yet-created sibling (by ID) will fail. The planner must create all items first, then add dependency edges in a second pass — or use the `depends_on` parameter on `create_backlog_item` only for already-created siblings (topological creation order).

## Prior Art / Comparable Systems

The integration-child dispatch (epic-integration-child) is the closest model: a single post-sibling item that depends on N others and gates the parent's `done` transition. The epic decomposition extends this by making the _creation_ of those N siblings automated (planner stage) rather than manual.

The chain firer's `maxInFlightChainFires` semaphore pattern directly applies to per-epic concurrency: a counting semaphore keyed by `parent_id` with capacity `epic_concurrency_cap` fits into the existing `dequeueBlockedSet` / `dequeueMu` machinery.

## Open Questions

1. **Re-plan atomicity**: when a re-plan adds new child items to the DAG, should in-flight children be paused until the new plan is validated, or continue running? (Pausing is safer but adds latency.)
2. **Budget accounting**: is `epic_budget_tokens` counted from session telemetry already emitted, or requires a new per-child token-usage aggregation query?
3. **Contract child definition**: should the planner be required to emit exactly one `contract` child, or zero-or-more? What is the enforcement mechanism if it emits none?
4. **needs_split threshold**: the description says N=2 rework rounds is a guess. Is there already review-round data in `get_flow_summary` to calibrate this, or should it be a configurable field rather than a hardcoded constant?
5. **UI scope**: is a read-only "Children" tab on the epic item detail view sufficient for the first ship, or is an interactive dependency-graph editor required?
