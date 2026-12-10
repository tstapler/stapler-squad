# Requirements: epic-item-decomposition

**Date**: 2026-11-30
**Type**: feature
**Complexity**: 5 — new item type, planner stage, DAG-topology dispatcher, re-plan loop, versioned plan, multiple new schema fields

## Problem Statement

Large features (e.g. session federation) run as a single backlog item, forcing agents through 10+ review rounds on partial diffs. There is no way to decompose a large feature into a DAG of focused child tasks that dispatch and close automatically, with automatic re-planning when a child stalls.

## Goals

1. Introduce an `epic` item type whose first pipeline stage is a planner that decomposes it into child items — each with an objective, file boundaries, machine-checkable criteria, and `depends_on` edges.
2. Dispatch children topologically: start any child whose blockers are `done`/`archived`, subject to a per-epic concurrency cap (~3-5) and a file-overlap check.
3. Auto-advance children as dependencies complete (re-evaluate the queue each time a child finishes).
4. Re-plan a slice (increment `plan_version`) when a child accumulates 2 rework cycles (`needs_split`) or creates a `discovered_from` child.
5. Escalate to the owner only on: unresolvable criteria ambiguity after one clarification, a detected dependency cycle, budget exceeded, or unattributable integration failure.
6. Order children so "contract" (interface/API) and "tracer-bullet" items come before feature slices.
7. Version the plan (`plan_version` integer, `plan_log` append-only JSONB) for auditability.

## Non-Goals

- A general project/hierarchy manager (this is scoped to flat epic→task DAGs).
- UI for manually editing the plan graph (read-only view is acceptable for V1).
- Supporting more than one active planner re-plan in flight (sequential, locked).
- Changing how non-epic items work.

## Acceptance Criteria

### AC-1 — Epic item type
Creating a backlog item with `item_type=epic` stores it and routes it through a new `epic_planner` pipeline stage rather than the normal `triage` stage. The epic's initial prompt becomes the input to the planner.

### AC-2 — Planner stage decomposes epic into child items
The planner session calls `create_backlog_item` (MCP tool) for each child, populating `objective`, `file_boundaries`, `acceptance_criteria`, and `depends_on` from the decomposition. Each child has `parent_id` pointing to the epic.

### AC-3 — Contract and tracer-bullet children dispatched first
The planner marks at least one child as `item_subtype=contract` and one as `item_subtype=tracer_bullet`; these receive implicit `depends_on=[]` (no blockers from siblings). All other slice items depend on the contract child(ren).

### AC-4 — Topological dispatch with concurrency cap
`DequeueNextQueuedItems` respects per-epic concurrency: at most `epic_concurrency_cap` (default 3, configurable) children of the same epic run simultaneously. Children with unresolved `depends_on` edges within the epic are skipped (existing `blocked_by_dependency` stuck reason). File-overlap check: two children that edit overlapping file sets do not run concurrently (recorded as a new `blocked_by_file_overlap` stuck reason).

### AC-5 — Auto-advance on dependency completion
When a child transitions to `done`, the system immediately re-evaluates which of its epic siblings can now be dequeued (removes the blocker edge, calls `DequeueNextQueuedItems` for the epic's children).

### AC-6 — Re-plan on needs_split or discovered_from
When a child reaches `rework_count >= 2` without transitioning to `done`, the system marks it `needs_split=true` and triggers a re-plan of the epic (increments `plan_version`, appends a `plan_log` entry). Similarly, when a child session creates a new `discovered_from` child, the epic's plan is updated. Re-plan is serialized (at most one in flight per epic).

### AC-7 — Plan versioning
`plan_version` starts at 1 and increments on every re-plan. `plan_log` is a JSONB array where each entry records `{version, reason, changed_children, timestamp}`. Both fields are readable via `GetBacklogItem`.

### AC-8 — Escalation triggers
The system escalates to the owner via `GuidanceRequest` on the epic item (and pauses child dispatch) when:
(a) criteria ambiguity is detected after one clarification attempt,
(b) a dependency cycle is introduced by a child,
(c) total token budget for the epic's children exceeds `epic_budget_tokens` (configurable),
(d) the integration child fails and `AttributeByFileOverlap` returns no confident attribution.
Escalation records the reason in `plan_log`.

### AC-9 — Integration child wired automatically
After planning completes, `create_epic_integration_child` is called automatically (using the existing RPC), so no separate manual step is needed. The epic cannot close until the integration child passes.

### AC-10 — Visible in UI
Epic items show a "Children" tab listing child items with their status and dependency edges. `plan_version` and the latest `plan_log` entry are displayed. A concurrency-cap indicator shows how many children are in-flight vs. the cap.

### AC-11 — Tests
Unit tests: planner decomposition (happy path, cycle detection, missing contract/tracer-bullet, budget exceeded), file-overlap check, re-plan trigger, escalation paths. At least one e2e spec: epic created → planner decomposes → contract+tracer-bullet dispatched → slice dispatched after contract done → epic closes via integration child.

## Dependencies

- **epic-integration-child** (shipped): `is_integration_child`, `integration_child_id`, `CreateEpicIntegrationChild` RPC — reused directly.
- **backlog-item-dependencies** (shipped): `AddBacklogItemDependency`, `blocked_by_dependency` stuck reason, `DequeueNextQueuedItems` — extended with per-epic cap and file-overlap check.
- **Pipeline mode** (shipped): `done_command_template` and `review_command_template` — new `epic_planner` pipeline mode extends this.
- **GuidanceRequest** (shipped): escalation channel — reused for criteria ambiguity and attribution failures.

## Source References

- Schema: `session/ent/schema/backlog_item.go`
- Integration-child fields (existing): lines 164–173
- Dependency store: `session/backlogstore/dependency_queries.go`, `session/backlogstore/dependency_writers.go`
- Dequeue: `server/services/backlogsvc/backlog_service_triage.go:793`
- Attribution: `session/backlogstore/integration_attribution.go:29`
- Pipeline mode seed: `session/pipelinemode/pipeline_mode_seed.go`
- Chain firer: `session/backlog/chains/firer.go`
- Proto: `proto/session/v1/backlog.proto`
- Guidance request: `session/ent/schema/guidance_request.go`
